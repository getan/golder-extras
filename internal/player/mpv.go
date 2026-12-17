package player

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// mpvBackend drives a long-lived mpv process over its JSON IPC socket.
//
// The socket carries newline-delimited JSON in both directions: a command is
// {"command":[...],"request_id":N} and the reply is {"request_id":N,"error":"success"}.
// Property changes arrive unsolicited as {"event":"property-change",...}, which
// is how end-of-file and pause state are observed without polling.
type mpvBackend struct {
	*shared

	path   string
	socket string
	opts   Options

	// startMu serializes (re)starting mpv. mu guards the connection and the
	// process that owns it.
	startMu sync.Mutex

	mu      sync.Mutex
	nextID  int
	pending map[int]chan error
	// closed means Close was called: this backend is finished and must not
	// start another mpv.
	closed bool
	// dead means the current mpv exited (the person closed its window, or it
	// crashed); the next Play starts a fresh one instead of writing to a
	// broken socket forever.
	dead bool
	// gen increments for every mpv process started. A watcher or reader from
	// an older generation must not mark the current one dead.
	gen    int
	cmd    *exec.Cmd
	conn   net.Conn
	enc    *json.Encoder
	exited chan struct{}
}

func newMPV(ctx context.Context, path, socketHint string, opts Options) (*mpvBackend, error) {
	socket := socketHint
	if socket == "" {
		socket = filepath.Join(os.TempDir(), fmt.Sprintf("golder-netease-%d.sock", os.Getpid()))
	}
	p := &mpvBackend{shared: newShared(), path: path, socket: socket, opts: opts,
		pending: map[int]chan error{}}
	if err := p.startMPV(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

// startMPV launches a fresh mpv on the backend's socket and connects to it.
// It is the one place a process is spawned. When the previous player is gone
// (the person closed its window, or it crashed), the next Play comes through
// here and gets a working player instead of failing on a dead socket.
func (p *mpvBackend) startMPV(ctx context.Context) error {
	p.startMu.Lock()
	defer p.startMu.Unlock()

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return fmt.Errorf("mpv is closed")
	}
	live := !p.dead && p.cmd != nil
	p.mu.Unlock()
	if live {
		return nil
	}

	_ = os.Remove(p.socket)
	cmd := exec.Command(p.path, mpvStartArgs(p.socket, p.opts)...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start mpv: %w", err)
	}

	// mpv may take a moment to create the socket; poll briefly rather than
	// sleeping a fixed amount that is either too short or too slow.
	deadline := time.Now().Add(5 * time.Second)
	var conn net.Conn
	for time.Now().Before(deadline) {
		if c, err := net.Dial("unix", p.socket); err == nil {
			conn = c
			break
		}
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if conn == nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("mpv did not open its IPC socket")
	}
	exited := make(chan struct{})
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = conn.Close()
		_ = cmd.Process.Kill()
		go func() { _ = cmd.Wait() }()
		return fmt.Errorf("mpv is closed")
	}
	p.gen++
	gen := p.gen
	p.cmd = cmd
	p.conn = conn
	p.enc = json.NewEncoder(conn)
	p.dead = false
	p.exited = exited
	p.mu.Unlock()

	go p.readLoop(bufio.NewReader(conn), gen)
	go p.watch(cmd, gen, exited)
	// Track position for the lyric panel. observe_property is a one-time
	// subscription; mpv then pushes time-pos as it changes.
	go func() { _ = p.command(context.Background(), "observe_property", 1, "time-pos") }()
	go func() { _ = p.command(context.Background(), "observe_property", 2, "duration") }()
	return nil
}

// watch reaps the child and marks its generation dead when it exits. The
// watcher owns Wait; no other caller may wait on the same child.
func (p *mpvBackend) watch(cmd *exec.Cmd, gen int, exited chan struct{}) {
	err := cmd.Wait()
	close(exited)
	p.fail(gen, err)
}

// fail marks the current mpv generation dead and wakes everyone waiting on it.
// A stale reader or old process (gen mismatch) must not touch the new one
// after a restart.
func (p *mpvBackend) fail(gen int, cause error) {
	p.mu.Lock()
	if gen != p.gen || p.closed || p.dead {
		p.mu.Unlock()
		return
	}
	p.dead = true
	conn := p.conn
	msg := "mpv exited"
	if cause != nil {
		msg += ": " + cause.Error()
	}
	err := errors.New(msg)
	for id, ch := range p.pending {
		select {
		case ch <- err:
		default:
		}
		delete(p.pending, id)
	}
	// Set stopped before unlocking so nobody sees dead with stale state.
	// A closed window is not a finished track: no EventEnded here, which would
	// make netease auto-advance and respawn mpv in a loop.
	p.setState(StateStopped)
	p.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

// alive reports whether the current mpv is still usable.
func (p *mpvBackend) alive() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.closed && !p.dead
}

// stale reports whether a reader belongs to an older generation.
func (p *mpvBackend) stale(gen int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return gen != p.gen || p.closed
}

// mpvStartArgs builds the command line. Video mode opens mpv's own window
// (gpu) instead of disabling video, so the frames never pass through the
// terminal; other callers keep --no-video.
func mpvStartArgs(socket string, opts Options) []string {
	args := []string{
		"--idle=yes",
		"--input-ipc-server=" + socket,
		"--really-quiet",
	}
	args = append(args, MPVHTTPHeaderArgs(opts.HTTPHeaders)...)
	if opts.Video {
		// A detached mpv's window is created behind the terminal and stays
		// there, so pressing Enter looked like nothing happened. Keep the
		// player above normal windows; GOLDER_BILI_MPV_ONTOP=0 opts out.
		args = append(args, "--vo=gpu", "--force-window=no")
		if os.Getenv("GOLDER_BILI_MPV_ONTOP") != "0" {
			args = append(args, "--ontop=yes")
		}
	} else {
		args = append(args, "--no-video")
	}
	if opts.Title != "" {
		args = append(args, "--title="+opts.Title)
	}
	args = append(args, opts.ExtraArgs...)
	return args
}

// MPVHTTPHeaderArgs renders custom HTTP headers for mpv's list option. Sorting
// keeps the generated command deterministic; one argument avoids shell quoting
// and preserves spaces in values such as a browser User-Agent.
func MPVHTTPHeaderArgs(headers map[string]string) []string {
	if len(headers) == 0 {
		return nil
	}
	keys := make([]string, 0, len(headers))
	values := make(map[string]string, len(headers))
	for key, value := range headers {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key != "" && value != "" {
			keys = append(keys, key)
			values[key] = value
		}
	}
	sort.Strings(keys)
	var userAgent string
	fields := make([]string, 0, len(keys))
	for _, key := range keys {
		if strings.EqualFold(key, "User-Agent") {
			// mpv's own --user-agent option replaces its default cleanly.
			// Putting User-Agent into --http-header-fields sends a duplicate
			// header and Bilibili's CDN answers 400 before FFmpeg reads a byte.
			userAgent = values[key]
			continue
		}
		fields = append(fields, key+": "+values[key])
	}
	var args []string
	if userAgent != "" {
		args = append(args, "--user-agent="+userAgent)
	}
	if len(fields) > 0 {
		args = append(args, "--http-header-fields="+strings.Join(fields, ","))
	}
	return args
}

func (p *mpvBackend) backendName() string { return "mpv" }

// naturalEnd reports whether mpv's end-file reason means the track finished by
// itself. "stop" is what loadfile emits when a new track replaces the current
// one, and must not advance the queue a second time.
func naturalEnd(reason string) bool {
	return reason == "eof" || reason == "error"
}

func (p *mpvBackend) Caps() Caps { return Caps{Pause: true, Seek: true, Next: true} }

// command sends one command and waits for its reply.
func (p *mpvBackend) command(ctx context.Context, args ...any) error {
	p.mu.Lock()
	select {
	case <-ctx.Done():
		p.mu.Unlock()
		return ctx.Err()
	default:
	}
	if p.closed {
		p.mu.Unlock()
		return fmt.Errorf("mpv is closed")
	}
	if p.dead {
		p.mu.Unlock()
		return fmt.Errorf("mpv exited")
	}
	p.nextID++
	id := p.nextID
	ch := make(chan error, 1)
	p.pending[id] = ch
	enc := p.enc
	gen := p.gen
	if err := enc.Encode(map[string]any{"command": args, "request_id": id}); err != nil {
		delete(p.pending, id)
		p.mu.Unlock()
		p.fail(gen, err)
		return fmt.Errorf("mpv command: %w", err)
	}
	p.mu.Unlock()

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		p.dropPending(id)
		return ctx.Err()
	case err := <-ch:
		return err
	case <-timer.C:
		p.dropPending(id)
		return fmt.Errorf("mpv did not answer %v", args)
	}
}

func (p *mpvBackend) dropPending(id int) {
	p.mu.Lock()
	delete(p.pending, id)
	p.mu.Unlock()
}

// readLoop consumes replies and events. Events are what make this a player
// rather than a fire-and-forget launcher: end-of-file is the only signal that a
// track finished, and pause state is echoed back after every command.
func (p *mpvBackend) readLoop(r *bufio.Reader, gen int) {
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			p.fail(gen, err)
			return
		}
		if p.stale(gen) {
			return
		}
		var msg struct {
			Event     string `json:"event"`
			Name      string `json:"name"`
			RequestID int    `json:"request_id"`
			Error     string `json:"error"`
			// end-file carries reason at the top level, beside the event name,
			// not inside data. Reading it from data silently dropped every
			// end-of-track event and disabled auto-advance.
			Reason string `json:"reason"`
			Data   any    `json:"data"`
		}
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		if msg.RequestID != 0 {
			p.mu.Lock()
			ch := p.pending[msg.RequestID]
			delete(p.pending, msg.RequestID)
			p.mu.Unlock()
			if ch != nil {
				if msg.Error != "" && msg.Error != "success" {
					ch <- fmt.Errorf("mpv: %s", msg.Error)
				} else {
					ch <- nil
				}
			}
			continue
		}
		switch msg.Event {
		case "end-file":
			// mpv emits end-file with reason "stop" when a new loadfile
			// replaces the current track. That event races the Play() call
			// that just set StatePlaying, and unconditionally storing
			// StateStopped here left the transport bar showing "▶ 播放" while
			// audio was already playing. Only a natural end (eof/error) or an
			// explicit stop may change the state; a replace-stop is ignored
			// because Play() owns the state for the new track.
			if naturalEnd(msg.Reason) {
				p.setState(StateStopped)
				p.emit(EventEnded)
			}
		case "property-change":
			switch msg.Name {
			case "time-pos":
				if pos, ok := msg.Data.(float64); ok {
					p.setPosition(pos)
				}
			case "duration":
				if d, ok := msg.Data.(float64); ok {
					p.setDuration(d)
				}
			case "pause":
				if paused, ok := msg.Data.(bool); ok {
					if paused {
						p.setState(StatePaused)
					} else {
						p.setState(StatePlaying)
					}
				}
			}
		}
	}
}

func (p *mpvBackend) Play(ctx context.Context, t Track) error {
	if t.URL == "" {
		return fmt.Errorf("track %d has no playable URL", t.ID)
	}
	if err := p.ensureLive(ctx); err != nil {
		return err
	}
	if err := p.load(ctx, t); err != nil {
		if p.alive() || ctx.Err() != nil {
			return err
		}
		// mpv died while the load was in flight: one fresh attempt.
		if rerr := p.startMPV(ctx); rerr != nil {
			return rerr
		}
		return p.load(ctx, t)
	}
	return nil
}

// ensureLive starts a fresh mpv after the previous one exited.
func (p *mpvBackend) ensureLive(ctx context.Context) error {
	p.mu.Lock()
	closed, dead := p.closed, p.dead
	p.mu.Unlock()
	if closed {
		return fmt.Errorf("mpv is closed")
	}
	if !dead {
		return nil
	}
	return p.startMPV(ctx)
}

// load asks mpv to replace its playlist with the track and attach a separate
// DASH audio stream when present.
func (p *mpvBackend) load(ctx context.Context, t Track) error {
	if err := p.command(ctx, "loadfile", t.URL, "replace"); err != nil {
		return err
	}
	if t.Audio != "" {
		// DASH delivers audio as a separate stream; audio-add attaches it to
		// the current entry. mpv may still be opening the video, so retry
		// briefly instead of failing on the first attempt.
		var err error
		for i := 0; i < 10; i++ {
			if err = p.command(ctx, "audio-add", t.Audio); err == nil {
				break
			}
			if !p.alive() {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		if err != nil {
			return fmt.Errorf("attach audio: %w", err)
		}
	}
	p.setPosition(0)
	p.set(t, StatePlaying)
	return nil
}

func (p *mpvBackend) Pause(ctx context.Context) error {
	if _, st, _, _ := p.Snapshot(); st != StatePlaying {
		return nil
	}
	if err := p.command(ctx, "set_property", "pause", true); err != nil {
		return err
	}
	p.setState(StatePaused)
	return nil
}

func (p *mpvBackend) Resume(ctx context.Context) error {
	if _, st, _, _ := p.Snapshot(); st != StatePaused {
		return nil
	}
	if err := p.command(ctx, "set_property", "pause", false); err != nil {
		return err
	}
	p.setState(StatePlaying)
	return nil
}

func (p *mpvBackend) Stop(ctx context.Context) error {
	if err := p.command(ctx, "stop"); err != nil {
		if !p.alive() {
			// The player is already gone; stopping it is a no-op.
			p.setState(StateStopped)
			return nil
		}
		return err
	}
	p.setState(StateStopped)
	return nil
}

func (p *mpvBackend) Seek(ctx context.Context, seconds float64) error {
	if err := p.command(ctx, "seek", seconds, "absolute"); err != nil {
		return err
	}
	return nil
}

func (p *mpvBackend) SetVolume(ctx context.Context, percent int) error {
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	if err := p.command(ctx, "set_property", "volume", percent); err != nil {
		return err
	}
	p.mu.Lock()
	p.volume = percent
	p.mu.Unlock()
	return nil
}

func (p *mpvBackend) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.dead = true
	conn := p.conn
	cmd := p.cmd
	exited := p.exited
	errClosed := fmt.Errorf("mpv is closed")
	for id, ch := range p.pending {
		select {
		case ch <- errClosed:
		default:
		}
		delete(p.pending, id)
	}
	p.mu.Unlock()

	if conn != nil {
		_ = conn.Close()
	}
	if cmd != nil && cmd.Process != nil {
		// Ask mpv to quit, then stop waiting for a clean exit: quitting is a
		// courtesy, not a requirement for a child we started.
		_ = cmd.Process.Signal(os.Interrupt)
		if exited != nil {
			select {
			case <-exited:
			case <-time.After(2 * time.Second):
				_ = cmd.Process.Kill()
				<-exited
			}
		}
	}
	_ = os.Remove(p.socket)
	return nil
}

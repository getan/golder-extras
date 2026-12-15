package player

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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
	cmd    *exec.Cmd
	conn   net.Conn
	enc    *json.Encoder
	r      *bufio.Reader

	mu      sync.Mutex
	nextID  int
	pending map[int]chan error
	closed  bool
}

func newMPV(ctx context.Context, path, socketHint string, opts Options) (*mpvBackend, error) {
	socket := socketHint
	if socket == "" {
		socket = filepath.Join(os.TempDir(), fmt.Sprintf("golder-netease-%d.sock", os.Getpid()))
	}
	_ = os.Remove(socket)
	cmd := exec.Command(path, mpvStartArgs(socket, opts)...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start mpv: %w", err)
	}
	p := &mpvBackend{shared: newShared(), path: path, socket: socket, cmd: cmd,
		pending: map[int]chan error{}}

	// mpv may take a moment to create the socket; poll briefly rather than
	// sleeping a fixed amount that is either too short or too slow.
	deadline := time.Now().Add(5 * time.Second)
	var conn net.Conn
	for time.Now().Before(deadline) {
		if c, err := net.Dial("unix", socket); err == nil {
			conn = c
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if conn == nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("mpv did not open its IPC socket")
	}
	p.conn = conn
	p.enc = json.NewEncoder(conn)
	p.r = bufio.NewReader(conn)
	go p.readLoop()
	// Track position for the lyric panel. observe_property is a one-time
	// subscription; mpv then pushes time-pos as it changes.
	go func() { _ = p.command(context.Background(), "observe_property", 1, "time-pos") }()
	go func() { _ = p.command(context.Background(), "observe_property", 2, "duration") }()
	return p, nil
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
	p.nextID++
	id := p.nextID
	ch := make(chan error, 1)
	p.pending[id] = ch
	enc := p.enc
	p.mu.Unlock()

	if err := enc.Encode(map[string]any{"command": args, "request_id": id}); err != nil {
		return fmt.Errorf("mpv command: %w", err)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		return fmt.Errorf("mpv did not answer %v", args)
	}
}

// readLoop consumes replies and events. Events are what make this a player
// rather than a fire-and-forget launcher: end-of-file is the only signal that a
// track finished, and pause state is echoed back after every command.
func (p *mpvBackend) readLoop() {
	for {
		line, err := p.r.ReadBytes('\n')
		if err != nil {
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
	p.mu.Unlock()

	if p.conn != nil {
		_ = p.conn.Close()
	}
	if p.cmd != nil && p.cmd.Process != nil {
		// Ask mpv to quit, then stop waiting for a clean exit: quitting is a
		// courtesy, not a requirement for a child we started.
		_ = p.cmd.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() {
			_ = p.cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = p.cmd.Process.Kill()
		}
	}
	_ = os.Remove(p.socket)
	return nil
}

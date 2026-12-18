package feishucli

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	tuiErrorTicks  = 4 // 3s ticks: keep an error visible for about 12 seconds
	composerHeight = 3
)

// TUI is the full-screen terminal client. Every action is one RPC to the daemon.
type TUI struct {
	ctx   context.Context
	state State

	width, height   int
	chats           []Chat
	chatSeen        map[string]int
	chatNotice      map[string]chatNoticeState
	cursor          int
	active          int
	activeID        string
	activeName      string
	messages        []Message
	status          Status
	loading         bool
	autoTried       bool
	composing       bool
	input           textinput.Model
	searching       bool
	search          textinput.Model
	msgScroll       int
	msgLinesCache   tuiMessageLinesCache
	hasOlder        bool
	olderLoading    bool
	olderEpoch      int
	imageCursor     int
	imageLoading    bool
	imagePaths      map[string]string
	preview         func(string) tea.Cmd
	notify          func(title, body string)
	cursorPos       *tuiCursorPosition
	chatsRefreshing bool
	autoRefreshing  bool
	err             error
	errTicks        int
	msg             string
}

type tuiStatusMsg struct {
	st Status
	er error
}

type tuiChatsMsg struct {
	res ChatListResult
	er  error
}

type tuiChatsRefreshMsg struct {
	res ChatListResult
	er  error
}

type tuiMessagesMsg struct {
	res         MessagesResult
	er          error
	older       bool
	prefetch    bool
	revealOlder bool
	requestChat *Chat
	olderEpoch  int
}

type tuiMessagesAutoMsg struct {
	res         MessagesResult
	er          error
	requestChat *Chat
}

type tuiSentMsg struct {
	chat *Chat
	er   error
}

type tuiActionMsg struct {
	st Status
	er error
}

type tuiTickMsg time.Time

type tuiImageMsg struct {
	url string
	res ImageResult
	er  error
}

type tuiPreviewDoneMsg struct {
	path string
	er   error
}

// RunTUI starts the full-screen client.
func RunTUI(ctx context.Context, state State) error {
	m := newTUI(ctx, state)
	out := newTUIOutput(os.Stdout, m.cursorPos)
	m.notify = out.Notify
	_, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(out)).Run()
	m.clearCursorPosition()
	return err
}

func newTUI(ctx context.Context, state State) *TUI {
	ti := textinput.New()
	ti.Placeholder = "输入飞书消息…"
	ti.CharLimit = 2000
	ti.Prompt = "✎ "
	si := textinput.New()
	si.Placeholder = "搜索会话…"
	si.CharLimit = 100
	si.Prompt = "搜索 "
	si.Width = 16
	return &TUI{
		ctx:         ctx,
		state:       state,
		active:      -1,
		input:       ti,
		search:      si,
		imageCursor: -1,
		imagePaths:  map[string]string{},
		preview:     launchImagePreview,
		cursorPos:   &tuiCursorPosition{},
	}
}

func (m *TUI) Init() tea.Cmd {
	return tea.Batch(m.prepare(), tickTUI())
}

func tickTUI() tea.Cmd {
	return tea.Tick(3*time.Second, func(t time.Time) tea.Msg { return tuiTickMsg(t) })
}

func (m *TUI) refreshStatus() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "status", nil, &st)
		return tuiStatusMsg{st: st, er: err}
	}
}

// prepare starts the browser and restores the messenger tab when `up` starts a
// fresh daemon (the previous daemon's Chrome was closed on exit).
func (m *TUI) prepare() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "prepare", nil, &st)
		return tuiStatusMsg{st: st, er: err}
	}
}

func (m *TUI) loadChats() tea.Cmd {
	return func() tea.Msg {
		var res ChatListResult
		err := CallOnce(m.ctx, m.state, "chats", nil, &res)
		return tuiChatsMsg{res: res, er: err}
	}
}

func (m *TUI) loadMessages(chat Chat) tea.Cmd {
	m.olderEpoch++
	requestChat := chat
	return func() tea.Msg {
		params := chatTargetParams(chat)
		var res MessagesResult
		err := CallOnce(m.ctx, m.state, "messages_latest", params, &res)
		return tuiMessagesMsg{res: res, er: err, requestChat: &requestChat}
	}
}

func (m *TUI) loadMessagesQuiet(chat Chat) tea.Cmd {
	requestChat := chat
	return func() tea.Msg {
		params := chatTargetParams(chat)
		var res MessagesResult
		err := CallOnce(m.ctx, m.state, "messages_latest", params, &res)
		return tuiMessagesAutoMsg{res: res, er: err, requestChat: &requestChat}
	}
}

func (m *TUI) loadOlderMessages(chat Chat, prefetch bool) tea.Cmd {
	return m.loadOlderMessagesWithReveal(chat, prefetch, false)
}

func (m *TUI) loadOlderMessagesManual(chat Chat) tea.Cmd {
	return m.loadOlderMessagesWithReveal(chat, false, true)
}

func (m *TUI) loadOlderMessagesWithReveal(chat Chat, prefetch, reveal bool) tea.Cmd {
	m.olderEpoch++
	epoch := m.olderEpoch
	requestChat := chat
	return func() tea.Msg {
		params := chatTargetParams(chat)
		var res MessagesResult
		err := CallOnce(m.ctx, m.state, "messages_older", params, &res)
		return tuiMessagesMsg{
			res:         res,
			er:          err,
			older:       true,
			prefetch:    prefetch,
			revealOlder: reveal,
			requestChat: &requestChat,
			olderEpoch:  epoch,
		}
	}
}

func (m *TUI) refreshChatsQuiet() tea.Cmd {
	return func() tea.Msg {
		var res ChatListResult
		err := CallOnce(m.ctx, m.state, "chats", nil, &res)
		return tuiChatsRefreshMsg{res: res, er: err}
	}
}

func chatTargetParams(chat Chat) map[string]any {
	params := map[string]any{"chat_index": chat.Index}
	if id := strings.TrimSpace(chat.ID); id != "" {
		params["chat_id"] = id
	}
	if name := strings.TrimSpace(chat.Name); name != "" {
		params["name"] = name
	}
	return params
}

func (m *TUI) refreshMessageStatus(chatName string) {
	if chatName == "" {
		chatName = m.activeChatName()
	}
	m.msg = fmt.Sprintf("%s · %d 条消息", chatName, len(m.messages))
	if refs := m.imageRefs(); len(refs) > 0 {
		m.msg += fmt.Sprintf(" · %d 张图片（[ / ] 选图，o 查看）", len(refs))
	}
}

func (m *TUI) sendMessage(chat Chat, text string) tea.Cmd {
	target := chatTargetParams(chat)
	return func() tea.Msg {
		first := make(map[string]any, len(target)+1)
		for k, v := range target {
			first[k] = v
		}
		first["text"] = text
		var conf Confirmation
		if err := CallOnce(m.ctx, m.state, "send", first, &conf); err != nil {
			return tuiSentMsg{chat: &chat, er: err}
		}
		var ok map[string]bool
		if err := CallOnce(m.ctx, m.state, "confirm",
			map[string]any{"id": conf.ID, "approve": true}, &ok); err != nil {
			return tuiSentMsg{chat: &chat, er: err}
		}
		second := make(map[string]any, len(target)+2)
		for k, v := range target {
			second[k] = v
		}
		second["text"] = text
		second["confirm_id"] = conf.ID
		var sent Sent
		if err := CallOnce(m.ctx, m.state, "send", second, &sent); err != nil {
			return tuiSentMsg{chat: &chat, er: err}
		}
		return tuiSentMsg{chat: &chat}
	}
}

func (m *TUI) login() tea.Cmd {
	return func() tea.Msg {
		var st Status
		err := CallOnce(m.ctx, m.state, "login", nil, &st)
		return tuiActionMsg{st: st, er: err}
	}
}

func (m *TUI) showErr(err error) {
	m.err, m.msg = err, ""
	m.errTicks = tuiErrorTicks
}

func (m *TUI) clearErr() {
	m.err = nil
	m.errTicks = 0
}

func (m *TUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.Width = maxInt(m.width-30, 8)
		leftW, _ := paneWidths(m.width)
		m.search.Width = maxInt(leftW-6, 4)
		return m, nil
	case tuiStatusMsg:
		m.status = msg.st
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		if msg.st.LoggedIn && !m.autoTried && !m.loading {
			m.autoTried, m.loading = true, true
			return m, m.loadChats()
		}
		return m, nil
	case tuiChatsMsg:
		m.loading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		m.chats = msg.res.Chats
		m.resetChatSeen(m.chats)
		m.chatsRefreshing = false
		m.syncActive()
		m.msg = fmt.Sprintf("已加载 %d 个会话", len(m.chats))
		m.clamp()
		return m, nil
	case tuiChatsRefreshMsg:
		m.chatsRefreshing = false
		if msg.er != nil {
			return m, nil
		}
		m.notifyChatChanges(msg.res.Chats)
		hadActive := m.activeID != "" || m.activeName != ""
		var before Chat
		if hadActive {
			before, _ = m.activeChat()
		}
		m.applyChats(msg.res.Chats)
		if hadActive && !m.loading && !m.autoRefreshing {
			if after, ok := m.activeChat(); ok && sameChat(before, after) && activeChatChangedForRefresh(before, after) {
				m.autoRefreshing = true
				m.olderEpoch++
				m.olderLoading = false
				return m, m.loadMessagesQuiet(after)
			}
		}
		return m, nil
	case tuiMessagesMsg:
		if msg.older {
			if msg.olderEpoch != 0 && msg.olderEpoch != m.olderEpoch {
				return m, nil
			}
			if msg.requestChat != nil && !m.activeChatMatches(*msg.requestChat) {
				return m, nil
			}
			m.olderLoading = false
			if msg.er != nil {
				if !msg.prefetch {
					m.showErr(msg.er)
				}
				return m, nil
			}
			_, contentH, _, _, rightW := m.layoutMetrics()
			contentWidth := m.messageContentWidth(rightW)
			beforeLines := 0
			if len(m.messages) > 0 && contentH > 0 {
				beforeLines = len(m.messageLines(contentWidth))
			}
			addedImages := 0
			for _, added := range msg.res.Messages {
				addedImages += len(added.Images)
			}
			combined := make([]Message, 0, len(msg.res.Messages)+len(m.messages))
			combined = append(combined, msg.res.Messages...)
			combined = append(combined, m.messages...)
			for i := range combined {
				combined[i].Index = i
			}
			m.messages = combined
			if m.imageCursor >= 0 {
				m.imageCursor += addedImages
			}
			if len(m.messages) > 0 && contentH > 0 {
				afterLines := len(m.messageLines(contentWidth))
				addedLines := afterLines - beforeLines
				if addedLines > 0 && (!msg.prefetch || m.msgScroll > 0) {
					m.msgScroll += addedLines
				}
				if msg.revealOlder {
					if addedLines > 0 {
						m.msgScroll = beforeLines
					} else {
						m.msgScroll += maxInt(contentH-1, 1)
					}
				}
				maxUp := maxInt(afterLines-contentH, 0)
				if m.msgScroll < 0 {
					m.msgScroll = 0
				}
				if m.msgScroll > maxUp {
					m.msgScroll = maxUp
				}
			}
			m.hasOlder = msg.res.HasOlder
			if !msg.prefetch {
				m.refreshMessageStatus(msg.res.Chat)
			}
			return m, nil
		}
		m.loading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		m.active = msg.res.ChatIndex
		m.activeID = msg.res.ChatID
		m.activeName = msg.res.Chat
		m.syncActive()
		m.messages = msg.res.Messages
		m.msgScroll = 0
		m.hasOlder = msg.res.HasOlder
		m.olderLoading = false
		m.imageLoading = false
		refs := m.imageRefs()
		if len(refs) > 0 {
			m.imageCursor = len(refs) - 1
		} else {
			m.imageCursor = -1
		}
		m.refreshMessageStatus(msg.res.Chat)
		if m.hasOlder {
			chat := Chat{Index: msg.res.ChatIndex, ID: msg.res.ChatID, Name: msg.res.Chat}
			if msg.requestChat != nil && (msg.requestChat.ID != "" || msg.requestChat.Name != "") {
				chat = *msg.requestChat
			}
			if active, ok := m.activeChat(); ok && (chat.ID != "" || chat.Name != "") && sameChat(active, chat) {
				chat = active
			}
			m.olderLoading = true
			return m, m.loadOlderMessages(chat, true)
		}
		return m, nil
	case tuiMessagesAutoMsg:
		m.autoRefreshing = false
		if msg.er != nil {
			return m, nil
		}
		if msg.requestChat != nil && !m.activeChatMatches(*msg.requestChat) {
			return m, nil
		}
		if !messagesHaveNewMessage(m.messages, msg.res.Messages) {
			return m, nil
		}
		m.active = msg.res.ChatIndex
		m.activeID = msg.res.ChatID
		m.activeName = msg.res.Chat
		m.syncActive()
		m.messages = msg.res.Messages
		m.msgScroll = 0
		m.hasOlder = msg.res.HasOlder
		m.olderLoading = false
		m.imageLoading = false
		refs := m.imageRefs()
		if len(refs) > 0 {
			m.imageCursor = len(refs) - 1
		} else {
			m.imageCursor = -1
		}
		m.refreshMessageStatus(msg.res.Chat)
		m.msg = "收到新消息 · " + m.msg
		return m, nil
	case tuiImageMsg:
		m.imageLoading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		path, err := m.storeImageFile(msg.url, msg.res)
		if err != nil {
			m.showErr(err)
			return m, nil
		}
		if m.imagePaths == nil {
			m.imagePaths = map[string]string{}
		}
		m.imagePaths[msg.url] = path
		m.clearErr()
		m.msg = "正在打开图片…"
		preview := m.preview
		if preview == nil {
			preview = launchImagePreview
		}
		return m, preview(path)
	case tuiPreviewDoneMsg:
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		if msg.path != "" {
			m.msg = "已打开图片: " + msg.path
		} else {
			m.msg = "已打开图片"
		}
		return m, nil
	case tuiSentMsg:
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.clearErr()
		m.msg = "已发送"
		m.hasOlder = false
		m.olderLoading = false
		if msg.chat != nil {
			return m, m.loadMessages(*msg.chat)
		}
		if chat, ok := m.activeChat(); ok {
			return m, m.loadMessages(chat)
		}
		return m, nil
	case tuiActionMsg:
		m.loading = false
		if msg.er != nil {
			m.showErr(msg.er)
			return m, nil
		}
		m.status = msg.st
		m.clearErr()
		m.msg = "浏览器操作已发送"
		return m, m.refreshStatus()
	case tuiTickMsg:
		if m.err != nil {
			if m.errTicks > 0 {
				m.errTicks--
			}
			if m.errTicks == 0 {
				m.err = nil
			}
		}
		cmds := []tea.Cmd{m.refreshStatus(), tickTUI()}
		if m.status.LoggedIn && !m.loading && !m.chatsRefreshing {
			m.chatsRefreshing = true
			cmds = append(cmds, m.refreshChatsQuiet())
		}
		return m, tea.Batch(cmds...)
	case tea.MouseMsg:
		return m.mouse(tea.MouseEvent(msg))
	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *TUI) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.searching {
		switch msg.String() {
		case "esc", "ctrl+c":
			m.clearSearch()
			m.cursor = 0
			m.clamp()
			return m, nil
		case "enter":
			if chat, ok := m.selectedChat(); ok {
				return m.openChat(chat)
			}
			return m, nil
		case "up":
			m.cursor--
			m.clamp()
			return m, nil
		case "down":
			m.cursor++
			m.clamp()
			return m, nil
		}
		before := m.search.Value()
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		if m.search.Value() != before {
			m.cursor = 0
			m.clamp()
		}
		return m, cmd
	}
	if m.composing {
		switch msg.String() {
		case "esc":
			m.composing = false
			m.input.Blur()
			return m, nil
		case "enter":
			text := strings.TrimSpace(m.input.Value())
			m.composing = false
			m.input.Blur()
			if text == "" {
				return m, nil
			}
			target, ok := m.activeChat()
			if !ok {
				target, ok = m.selectedChat()
			}
			if !ok {
				m.msg = "没有可发送的会话"
				return m, nil
			}
			return m, m.sendMessage(target, text)
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	switch msg.String() {
	case "q", "ctrl+c":
		var st Status
		_ = CallOnce(m.ctx, m.state, "shutdown", nil, &st)
		return m, tea.Quit
	case "u":
		return m.refreshMessagesUp()
	case "d", "r":
		return m.refreshMessagesDown()
	case "end", "e":
		return m.jumpToLatest()
	case "l":
		m.loading = true
		return m, m.login()
	case "/", "ctrl+f", "ctrl+k":
		m.composing = false
		m.input.Blur()
		m.search.Reset()
		m.searching = true
		m.cursor = 0
		m.clamp()
		return m, m.search.Focus()
	case "j", "down":
		m.cursor++
		m.clamp()
	case "k", "up":
		m.cursor--
		m.clamp()
	case "g":
		m.cursor = 0
	case "G":
		m.cursor = len(m.visibleChats()) - 1
		m.clamp()
	case "enter":
		if chat, ok := m.selectedChat(); ok {
			return m.openChat(chat)
		}
	case "[", "]":
		refs := m.imageRefs()
		if len(refs) == 0 {
			m.msg = "当前会话没有图片"
			return m, nil
		}
		if m.imageCursor < 0 || m.imageCursor >= len(refs) {
			m.imageCursor = len(refs) - 1
		} else if msg.String() == "]" {
			m.imageCursor = (m.imageCursor + 1) % len(refs)
		} else {
			m.imageCursor = (m.imageCursor - 1 + len(refs)) % len(refs)
		}
		m.scrollToImage(m.imageCursor)
		m.msg = fmt.Sprintf("图片 %d/%d · [ / ] 切换 · o 查看", m.imageCursor+1, len(refs))
		return m, nil
	case "o":
		refs := m.imageRefs()
		if len(refs) == 0 {
			m.msg = "当前会话没有图片"
			return m, nil
		}
		if m.imageCursor < 0 || m.imageCursor >= len(refs) {
			m.imageCursor = len(refs) - 1
		}
		return m.openImage(refs[m.imageCursor])
	case "i":
		if len(m.chats) == 0 {
			m.msg = "没有可发送的会话"
			return m, nil
		}
		m.composing = true
		m.input.Reset()
		return m, m.input.Focus()
	}
	return m, nil
}

func (m *TUI) refreshMessagesDown() (tea.Model, tea.Cmd) {
	m.loading = true
	m.autoTried = true
	m.hasOlder = false
	m.olderLoading = false
	m.msgScroll = 0
	m.msg = "正在向下刷新最新消息…"
	if chat, ok := m.activeChat(); ok {
		return m, tea.Batch(m.loadChats(), m.loadMessages(chat))
	}
	return m, m.loadChats()
}

func (m *TUI) refreshMessagesUp() (tea.Model, tea.Cmd) {
	if m.loading {
		m.msg = "正在加载消息…"
		return m, nil
	}
	chat, ok := m.activeChat()
	if !ok {
		m.msg = "当前没有可刷新的会话"
		return m, nil
	}
	pageStep := 1
	if _, contentH, _, _, _ := m.layoutMetrics(); contentH > 1 {
		pageStep = contentH - 1
	}
	if m.olderLoading {
		m.scrollMessages(pageStep)
		m.msg = "正在加载更早消息…"
		return m, nil
	}
	if !m.hasOlder {
		if len(m.messages) == 0 {
			m.msg = "当前会话没有消息"
			return m, nil
		}
		before := m.msgScroll
		m.scrollMessages(pageStep)
		if m.msgScroll == before {
			m.msg = "已到最早消息"
		}
		return m, nil
	}
	m.olderLoading = true
	m.msg = "正在向上加载更早消息…"
	return m, m.loadOlderMessagesManual(chat)
}

func (m *TUI) jumpToLatest() (tea.Model, tea.Cmd) {
	if len(m.messages) == 0 {
		m.msg = "当前会话没有消息"
		return m, nil
	}
	m.msgScroll = 0
	m.msg = "已到最新消息"
	return m, nil
}

func activeChatChangedForRefresh(before, after Chat) bool {
	return before.Preview != after.Preview ||
		before.Time != after.Time ||
		after.Unread > before.Unread ||
		before.MentionMe != after.MentionMe ||
		before.MentionAll != after.MentionAll
}

func lastMessageSignature(messages []Message) string {
	if len(messages) == 0 {
		return ""
	}
	msg := messages[len(messages)-1]
	var b strings.Builder
	b.WriteString(msg.Sender)
	b.WriteByte(0)
	b.WriteString(msg.Time)
	b.WriteByte(0)
	b.WriteString(msg.Text)
	b.WriteByte(0)
	if msg.Self {
		b.WriteByte('1')
	} else {
		b.WriteByte('0')
	}
	for _, img := range msg.Images {
		b.WriteByte(0)
		b.WriteString(img)
	}
	return b.String()
}

func messagesHaveNewMessage(old, fresh []Message) bool {
	if len(fresh) == 0 {
		return false
	}
	if len(old) == 0 {
		return true
	}
	return lastMessageSignature(old) != lastMessageSignature(fresh)
}

func (m *TUI) clamp() {
	n := len(m.visibleChats())
	if n == 0 {
		m.cursor = 0
		return
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= n {
		m.cursor = n - 1
	}
}

func (m *TUI) searchQuery() string {
	return strings.TrimSpace(m.search.Value())
}

func (m *TUI) visibleChats() []Chat {
	q := strings.ToLower(m.searchQuery())
	if q == "" {
		return m.chats
	}
	out := make([]Chat, 0, len(m.chats))
	for _, c := range m.chats {
		if strings.Contains(strings.ToLower(c.Name), q) ||
			strings.Contains(strings.ToLower(c.Preview), q) {
			out = append(out, c)
		}
	}
	return out
}

func (m *TUI) selectedChat() (Chat, bool) {
	chats := m.visibleChats()
	if len(chats) == 0 {
		return Chat{}, false
	}
	i := m.cursor
	if i < 0 || i >= len(chats) {
		i = 0
	}
	return chats[i], true
}

func (m *TUI) clearSearch() {
	m.searching = false
	m.search.Reset()
	m.search.Blur()
}

func (m *TUI) openChat(chat Chat) (tea.Model, tea.Cmd) {
	m.clearSearch()
	m.composing = false
	m.input.Blur()
	m.cursor = 0
	for i, c := range m.chats {
		if sameChat(c, chat) {
			m.cursor = i
			break
		}
	}
	m.clamp()
	m.msgScroll = 0
	m.hasOlder = false
	m.olderLoading = false
	m.imageCursor = -1
	m.imageLoading = false
	m.autoTried = true
	m.loading = true
	return m, m.loadMessages(chat)
}

func (m *TUI) applyChats(chats []Chat) {
	prev, hadPrev := m.selectedChat()
	m.chats = chats
	if hadPrev {
		visible := m.visibleChats()
		found := false
		for i := range visible {
			if sameChat(visible[i], prev) {
				m.cursor = i
				found = true
				break
			}
		}
		if !found {
			m.clamp()
		}
	} else {
		m.clamp()
	}
	m.syncActive()
}

func (m *TUI) syncActive() {
	for i, c := range m.chats {
		if (m.activeID != "" && c.ID == m.activeID) ||
			(m.activeID == "" && m.activeName != "" && c.Name == m.activeName) {
			m.active = i
			m.activeID = c.ID
			m.activeName = c.Name
			return
		}
	}
	if m.activeName != "" {
		for i, c := range m.chats {
			if c.Name == m.activeName {
				m.active = i
				m.activeID = c.ID
				return
			}
		}
	}
}

func (m *TUI) activeChat() (Chat, bool) {
	if m.activeID != "" || m.activeName != "" {
		for _, c := range m.chats {
			if (m.activeID != "" && c.ID == m.activeID) ||
				(m.activeID == "" && m.activeName != "" && c.Name == m.activeName) {
				return c, true
			}
		}
		if m.activeName != "" {
			for _, c := range m.chats {
				if c.Name == m.activeName {
					return c, true
				}
			}
			return Chat{Index: m.active, ID: m.activeID, Name: m.activeName}, true
		}
	}
	if m.active >= 0 && m.active < len(m.chats) {
		return m.chats[m.active], true
	}
	return Chat{}, false
}

func (m *TUI) activeChatMatches(chat Chat) bool {
	if chat.ID == "" && chat.Name == "" {
		return m.active == chat.Index
	}
	active, ok := m.activeChat()
	if !ok {
		return false
	}
	return sameChat(active, chat)
}

func (m *TUI) activeChatName() string {
	if c, ok := m.activeChat(); ok && c.Name != "" {
		return c.Name
	}
	return m.activeName
}

func (m *TUI) isActiveChat(c Chat) bool {
	if m.activeID != "" && c.ID != "" {
		return c.ID == m.activeID
	}
	if m.activeName != "" {
		return c.Name == m.activeName
	}
	return c.Index == m.active
}

// layoutMetrics returns the pane body height, the number of content rows above
// the composer, the absolute composer top row, and the pane widths.
func (m *TUI) layoutMetrics() (bodyH, contentH, composerTop, leftW, rightW int) {
	bodyH = maxInt(m.height-2-composerHeight, 1)
	contentH = bodyH - 1
	if contentH < 0 {
		contentH = 0
	}
	composerTop = 1 + bodyH
	leftW, rightW = paneWidths(m.width)
	return
}

func (m *TUI) chatListStart(chatRows int) int {
	n := len(m.visibleChats())
	if n == 0 || chatRows <= 0 || m.cursor < chatRows {
		return 0
	}
	return m.cursor - chatRows + 1
}

func (m *TUI) mouse(ev tea.MouseEvent) (tea.Model, tea.Cmd) {
	_, contentH, composerTop, leftW, _ := m.layoutMetrics()
	chatRows := maxInt(contentH-1, 0)
	if ev.IsWheel() {
		var cmd tea.Cmd
		switch ev.Button {
		case tea.MouseButtonWheelUp:
			cmd = m.handleWheel(ev.X, ev.Y, -1)
		case tea.MouseButtonWheelDown:
			cmd = m.handleWheel(ev.X, ev.Y, 1)
		}
		return m, cmd
	}
	if ev.Action != tea.MouseActionPress || ev.Button != tea.MouseButtonLeft {
		return m, nil
	}
	inComposer := ev.Y >= composerTop && ev.Y < composerTop+composerHeight && ev.X > leftW
	if inComposer {
		if m.searching {
			m.clearSearch()
			m.clamp()
		}
		if len(m.chats) == 0 {
			m.msg = "没有可发送的会话"
			return m, nil
		}
		m.composing = true
		return m, m.input.Focus()
	}
	if contentH > 0 && ev.Y == 2 && ev.X >= 0 && ev.X < leftW {
		m.composing = false
		m.input.Blur()
		m.searching = true
		return m, m.search.Focus()
	}
	inChatRows := chatRows > 0 && ev.Y >= 3 && ev.Y < composerTop
	if inChatRows && ev.X >= 0 && ev.X < leftW {
		row := ev.Y - 3
		visible := m.visibleChats()
		idx := m.chatListStart(chatRows) + row
		if row >= 0 && row < chatRows && idx >= 0 && idx < len(visible) {
			return m.openChat(visible[idx])
		}
	}
	if !m.searching && !m.composing {
		if ref, ok := m.imageHitAt(ev.X, ev.Y); ok {
			return m.openImage(ref)
		}
	}
	if m.searching {
		m.clearSearch()
		m.cursor = 0
		m.clamp()
	}
	if m.composing {
		m.composing = false
		m.input.Blur()
	}
	return m, nil
}

// handleWheel scrolls the conversation list when the pointer is over the left
// pane and the message view when it is over the right pane. dir is -1 for wheel
// up and +1 for wheel down.
func (m *TUI) handleWheel(x, y, dir int) tea.Cmd {
	_, contentH, composerTop, leftW, _ := m.layoutMetrics()
	if contentH <= 0 || y < 2 || y >= composerTop {
		return nil
	}
	if x >= 0 && x < leftW {
		if y < 3 {
			return nil // search row
		}
		m.cursor += dir
		m.clamp()
		return nil
	}
	if x > leftW {
		m.scrollMessages(-dir * 3)
		if dir < 0 {
			return m.maybeLoadOlderMessages(contentH)
		}
	}
	return nil
}

func (m *TUI) maybeLoadOlderMessages(contentH int) tea.Cmd {
	if !m.hasOlder || m.olderLoading || m.loading {
		return nil
	}
	chat, ok := m.activeChat()
	if !ok {
		return nil
	}
	_, _, _, _, rightW := m.layoutMetrics()
	totalLines := 0
	if len(m.messages) > 0 {
		totalLines = len(m.messageLines(m.messageContentWidth(rightW)))
	}
	maxUp := maxInt(totalLines-contentH, 0)
	if maxUp-m.msgScroll > maxInt(contentH, 1) {
		return nil
	}
	m.olderLoading = true
	m.msg = "正在加载更早消息…"
	return m.loadOlderMessages(chat, false)
}

func (m *TUI) scrollMessages(delta int) {
	_, contentH, _, _, rightW := m.layoutMetrics()
	if contentH <= 0 || len(m.messages) == 0 {
		return
	}
	maxUp := maxInt(len(m.messageLines(m.messageContentWidth(rightW)))-contentH, 0)
	m.msgScroll += delta
	if m.msgScroll < 0 {
		m.msgScroll = 0
	}
	if m.msgScroll > maxUp {
		m.msgScroll = maxUp
	}
}

var (
	styleTitle      = lipgloss.NewStyle().Bold(true)
	styleActive     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	styleOpened     = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))
	stylePaneTitle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	styleSender     = lipgloss.NewStyle().Bold(true)
	styleSelfSender = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	styleDim        = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	styleErr        = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	styleUnread     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196"))
)

func (m *TUI) View() string {
	if m.width == 0 {
		m.clearCursorPosition()
		return "loading…"
	}
	var b strings.Builder
	session := "未登录"
	if m.status.LoggedIn {
		session = "已登录"
	}
	if m.loading {
		session += " · 加载中…"
	}
	head := "飞书  " + session
	if len(m.chats) > 0 {
		head += fmt.Sprintf(" · %d 个会话", len(m.chats))
	}
	headStyled := styleTitle.Render("飞书") + "  " + styleDim.Render(session)
	if len(m.chats) > 0 {
		headStyled += styleDim.Render(fmt.Sprintf(" · %d 个会话", len(m.chats)))
	}
	hint := "j/k 选择 · / 搜索 · Enter 打开 · i 输入 · u↑ d↓ End最新 · l 登录 · q 退出"
	if lipgloss.Width(headStyled)+2+lipgloss.Width(hint) <= m.width {
		pad := m.width - lipgloss.Width(headStyled) - lipgloss.Width(hint)
		b.WriteString(headStyled + strings.Repeat(" ", maxInt(pad, 2)) + styleDim.Render(hint) + "\n")
	} else {
		b.WriteString(clipDisplay(head, m.width) + "\n")
	}

	bodyH, contentH, _, leftW, rightW := m.layoutMetrics()
	bodyRows := make([]string, 0, bodyH)
	visible := m.visibleChats()
	msgCells, msgInfo := m.messagePane(rightW, contentH)
	chatRows := maxInt(contentH-1, 0)
	listStart := m.chatListStart(chatRows)
	listScroll := newChatListScrollInfo(len(visible), chatRows, listStart)
	leftContentW := leftW
	leftBarW := 0
	if listScroll.overflow() && leftW >= 12 {
		leftBarW = 1
		leftContentW = leftW - 1
	}

	leftHeader := "会话"
	if len(m.chats) > 0 {
		if m.searchQuery() != "" {
			leftHeader = fmt.Sprintf("会话 · %d/%d", len(visible), len(m.chats))
		} else {
			leftHeader = fmt.Sprintf("会话 · %d", len(m.chats))
		}
	}
	if listScroll.overflow() {
		leftHeader += fmt.Sprintf(" · %d%%", listScroll.percent())
	}
	leftHeaderCell := padDisplay(stylePaneTitle.Render(clipDisplay(leftHeader, leftW)), leftW)
	rightHeader := "消息"
	switch {
	case m.activeChatName() != "":
		rightHeader = "消息 · " + m.activeChatName()
	case m.loading:
		rightHeader = "消息 · 加载中…"
	}
	if msgInfo.maxUp > 0 {
		rightHeader += fmt.Sprintf(" · %d%%", msgInfo.percent())
	}
	if refs := m.imageRefs(); len(refs) > 0 {
		cur := m.imageCursor
		if cur < 0 || cur >= len(refs) {
			cur = len(refs) - 1
		}
		rightHeader += fmt.Sprintf(" · 图 %d/%d", cur+1, len(refs))
	}
	rightHeaderCell := padDisplay(stylePaneTitle.Render(clipDisplay(rightHeader, rightW)), rightW)
	bodyRows = append(bodyRows, leftHeaderCell+styleDim.Render("│")+rightHeaderCell)

	for r := 0; r < contentH; r++ {
		var leftCell string
		if r == 0 {
			leftCell = m.searchCell(leftW)
		} else {
			row := r - 1
			i := listStart + row
			var content string
			switch {
			case len(visible) == 0:
				if row == 0 {
					text := "  暂无会话"
					switch {
					case m.searchQuery() != "":
						text = "  没有匹配的会话"
					case m.loading:
						text = "  正在加载会话…"
					}
					content = padDisplay(styleDim.Render(clipDisplay(text, leftContentW)), leftContentW)
				} else {
					content = strings.Repeat(" ", leftContentW)
				}
			case i >= len(visible):
				content = strings.Repeat(" ", leftContentW)
			default:
				content = m.chatCell(visible[i], i, leftContentW)
			}
			if leftBarW > 0 {
				leftCell = content + listScroll.barCell(row)
			} else {
				leftCell = content
			}
		}

		bodyRows = append(bodyRows, leftCell+styleDim.Render("│")+msgCells[r])
	}
	for _, row := range bodyRows {
		b.WriteString(row + "\n")
	}
	for _, row := range m.composerBox() {
		b.WriteString(row + "\n")
	}
	b.WriteString(m.statusLine())
	m.updateCursorPosition()
	return padToHeight(b.String(), m.height)
}

func (m *TUI) searchCell(width int) string {
	if width <= 0 {
		return ""
	}
	if m.searching {
		view, _ := textInputDisplay(m.search)
		if lipgloss.Width(view) > width {
			view = clipDisplay(m.search.Prompt+m.search.Value(), width)
		}
		return padDisplay(view, width)
	}
	label := " 搜索会话…"
	hint := "/"
	if lipgloss.Width(label)+lipgloss.Width(hint)+1 <= width {
		gap := width - lipgloss.Width(label) - lipgloss.Width(hint)
		return styleDim.Render(label + strings.Repeat(" ", maxInt(gap, 1)) + hint)
	}
	return padDisplay(styleDim.Render(clipDisplay(label, width)), width)
}

func (m *TUI) chatCell(c Chat, visibleIndex, width int) string {
	prefix := "  "
	selected := visibleIndex == m.cursor
	active := m.isActiveChat(c)
	switch {
	case selected:
		prefix = "› "
	case active:
		prefix = "• "
	}
	badge := ""
	if c.Unread > 0 {
		badge = fmt.Sprintf("[%d]", c.Unread)
		if c.Unread > 99 {
			badge = "[99+]"
		}
	}
	nameRoom := width - lipgloss.Width(prefix)
	if badge != "" {
		nameRoom -= lipgloss.Width(badge) + 1
	}
	if nameRoom < 1 {
		nameRoom = 1
	}
	name := clipDisplay(c.Name, nameRoom)
	preview := ""
	used := lipgloss.Width(prefix) + lipgloss.Width(name)
	if badge != "" {
		used += lipgloss.Width(badge) + 1
	}
	if c.Preview != "" {
		if room := width - used - 2; room > 4 {
			preview = clipDisplay(c.Preview, room)
		}
	}
	var line string
	switch {
	case selected:
		line = styleActive.Render(clipDisplay(prefix+name, width))
	case active:
		line = styleOpened.Render(clipDisplay(prefix+name, width))
	case c.Unread > 0 && !c.Muted:
		line = styleTitle.Render(clipDisplay(prefix+name, width))
	default:
		line = clipDisplay(prefix+name, width)
	}
	if badge != "" {
		if c.Muted {
			line += " " + styleDim.Render(badge)
		} else {
			line += " " + styleUnread.Render(badge)
		}
	}
	if preview != "" {
		line += "  " + styleDim.Render(preview)
	}
	return padDisplay(line, width)
}

type tuiImageRef struct {
	Index      int
	MessageIdx int
	ImageIdx   int
	URL        string
}

type tuiImageLine struct {
	Ref       tuiImageRef
	ButtonCol int
	ButtonW   int
}

func (m *TUI) imageRefs() []tuiImageRef {
	var refs []tuiImageRef
	for mi, msg := range m.messages {
		for ii, url := range msg.Images {
			refs = append(refs, tuiImageRef{
				Index:      len(refs),
				MessageIdx: mi,
				ImageIdx:   ii,
				URL:        url,
			})
		}
	}
	return refs
}

func imagePlaceholderLine(label string, selected bool, width int) (string, int, int) {
	button := "[显示]"
	buttonW := lipgloss.Width(button)
	buttonStyle := styleOpened
	if selected {
		buttonStyle = styleActive
	}
	if width < buttonW {
		return clipDisplay(button, maxInt(width, 1)), 0, 0
	}
	room := width - buttonW
	if room <= 0 {
		return buttonStyle.Render(button), 0, buttonW
	}
	prefix := label
	if lipgloss.Width(prefix) > room-1 {
		prefix = clipDisplay(prefix, maxInt(room-1, 0))
	}
	if lipgloss.Width(prefix) < room {
		prefix += " "
	}
	prefix = clipDisplay(prefix, room)
	return styleDim.Render(prefix) + buttonStyle.Render(button), lipgloss.Width(prefix), buttonW
}

func (m *TUI) messageLines(width int) []string {
	lines, _ := m.messageLinesWithImages(width)
	return lines
}

type tuiMessageLinesCache struct {
	valid       bool
	width       int
	imageCursor int
	fingerprint uint64
	lines       []string
	hits        map[int]tuiImageLine
}

func messageLinesFingerprint(messages []Message, imageCursor int) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	mixByte := func(b byte) {
		h ^= uint64(b)
		h *= prime64
	}
	mixInt := func(v int) {
		u := uint64(v)
		for i := 0; i < 8; i++ {
			mixByte(byte(u))
			u >>= 8
		}
	}
	mixString := func(s string) {
		for i := 0; i < len(s); i++ {
			mixByte(s[i])
		}
		mixByte(0xff)
	}
	mixInt(imageCursor)
	mixInt(len(messages))
	for _, msg := range messages {
		mixString(msg.Sender)
		mixString(msg.Time)
		mixString(msg.Text)
		mixInt(msg.Index)
		if msg.Self {
			mixByte(1)
		} else {
			mixByte(0)
		}
		mixInt(len(msg.Images))
		for _, img := range msg.Images {
			mixString(img)
		}
	}
	return h
}

func (m *TUI) messageLinesWithImages(width int) ([]string, map[int]tuiImageLine) {
	fingerprint := messageLinesFingerprint(m.messages, m.imageCursor)
	if m.msgLinesCache.valid &&
		m.msgLinesCache.width == width &&
		m.msgLinesCache.imageCursor == m.imageCursor &&
		m.msgLinesCache.fingerprint == fingerprint {
		return m.msgLinesCache.lines, m.msgLinesCache.hits
	}
	inner := maxInt(width-2, 4)
	var lines []string
	hits := make(map[int]tuiImageLine)
	imageIndex := 0
	for i, msg := range m.messages {
		who := msg.Sender
		if who == "" {
			who = "?"
		}
		headerStyle := styleSender
		if msg.Self {
			headerStyle = styleSelfSender
			if who == "?" {
				who = "我"
			}
		}
		head := who
		if msg.Time != "" {
			head += "  " + msg.Time
		}
		lines = append(lines, headerStyle.Render(clipDisplay(head, width)))
		if text := strings.TrimSpace(msg.Text); text != "" {
			for _, rawLine := range strings.Split(text, "\n") {
				line := strings.TrimSpace(rawLine)
				if isClickableURL(line) {
					for _, l := range wrapHyperlinkLines(line, inner) {
						lines = append(lines, "  "+l)
					}
					continue
				}
				for _, l := range wrapDisplay(rawLine, inner) {
					lines = append(lines, "  "+l)
				}
			}
		}
		for j := range msg.Images {
			label := "  [图片]"
			if len(msg.Images) > 1 {
				label = fmt.Sprintf("  [图片 %d/%d]", j+1, len(msg.Images))
			}
			line, buttonCol, buttonW := imagePlaceholderLine(label, imageIndex == m.imageCursor, width)
			lineIdx := len(lines)
			lines = append(lines, line)
			if buttonW > 0 {
				hits[lineIdx] = tuiImageLine{
					Ref: tuiImageRef{
						Index:      imageIndex,
						MessageIdx: i,
						ImageIdx:   j,
						URL:        msg.Images[j],
					},
					ButtonCol: buttonCol,
					ButtonW:   buttonW,
				}
			}
			imageIndex++
		}
		if i < len(m.messages)-1 {
			lines = append(lines, "")
		}
	}
	m.msgLinesCache = tuiMessageLinesCache{
		valid:       true,
		width:       width,
		imageCursor: m.imageCursor,
		fingerprint: fingerprint,
		lines:       lines,
		hits:        hits,
	}
	return lines, hits
}

type messageScrollInfo struct {
	maxUp int
	up    int
}

func (i messageScrollInfo) percent() int {
	if i.maxUp <= 0 {
		return 100
	}
	pct := 100 - (i.up*100)/i.maxUp
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

type chatListScrollInfo struct {
	n        int
	rows     int
	start    int
	maxStart int
	thumbTop int
	thumbH   int
}

func newChatListScrollInfo(n, rows, start int) chatListScrollInfo {
	if rows < 0 {
		rows = 0
	}
	maxStart := maxInt(n-rows, 0)
	if start < 0 {
		start = 0
	}
	if start > maxStart {
		start = maxStart
	}
	info := chatListScrollInfo{n: n, rows: rows, start: start, maxStart: maxStart}
	if rows > 0 && n > rows {
		info.thumbH = (rows * rows) / n
		if info.thumbH < 1 {
			info.thumbH = 1
		}
		if info.thumbH > rows {
			info.thumbH = rows
		}
		span := rows - info.thumbH
		if span > 0 && maxStart > 0 {
			info.thumbTop = (start*span + maxStart/2) / maxStart
		}
	}
	return info
}

func (i chatListScrollInfo) overflow() bool {
	return i.rows > 0 && i.n > i.rows
}

func (i chatListScrollInfo) percent() int {
	if i.maxStart <= 0 {
		return 100
	}
	pct := (i.start * 100) / i.maxStart
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func (i chatListScrollInfo) barCell(row int) string {
	if !i.overflow() || row < 0 || row >= i.rows {
		return " "
	}
	if row >= i.thumbTop && row < i.thumbTop+i.thumbH {
		return styleOpened.Render("█")
	}
	return styleDim.Render("│")
}

// messageContentWidth reserves the last column of the right pane for a
// scrollbar when the pane is wide enough.
func (m *TUI) messageContentWidth(rightW int) int {
	if rightW >= 8 {
		return rightW - 1
	}
	return maxInt(rightW, 1)
}

func (m *TUI) allMessageLinesWithImages(rightW int) ([]string, map[int]tuiImageLine) {
	width := m.messageContentWidth(rightW)
	switch {
	case len(m.messages) > 0:
		return m.messageLinesWithImages(width)
	case m.loading:
		return []string{styleDim.Render(clipDisplay("  正在加载消息…", width))}, nil
	default:
		return []string{styleDim.Render(clipDisplay("  选择左侧会话，按 Enter 查看消息", width))}, nil
	}
}

func (m *TUI) allMessageLines(rightW int) []string {
	lines, _ := m.allMessageLinesWithImages(rightW)
	return lines
}

func (m *TUI) messageWindow(totalLines, contentH int) (start, up, maxUp int) {
	maxUp = maxInt(totalLines-contentH, 0)
	up = m.msgScroll
	if up < 0 {
		up = 0
	}
	if up > maxUp {
		up = maxUp
	}
	start = totalLines - up - contentH
	if start < 0 {
		start = 0
	}
	if start > totalLines {
		start = totalLines
	}
	return start, up, maxUp
}

func (m *TUI) scrollToImage(index int) {
	_, contentH, _, _, rightW := m.layoutMetrics()
	if contentH <= 0 {
		return
	}
	lines, hits := m.allMessageLinesWithImages(rightW)
	lineIdx := -1
	for li, hit := range hits {
		if hit.Ref.Index == index {
			lineIdx = li
			break
		}
	}
	if lineIdx < 0 {
		return
	}
	start, _, maxUp := m.messageWindow(len(lines), contentH)
	if lineIdx < start {
		m.msgScroll = len(lines) - contentH - lineIdx
	} else if lineIdx >= start+contentH {
		m.msgScroll = len(lines) - lineIdx - 1
	}
	if m.msgScroll < 0 {
		m.msgScroll = 0
	}
	if m.msgScroll > maxUp {
		m.msgScroll = maxUp
	}
}

func (m *TUI) imageHitAt(x, y int) (tuiImageRef, bool) {
	_, contentH, composerTop, leftW, rightW := m.layoutMetrics()
	if contentH <= 0 || y < 2 || y >= composerTop || x <= leftW {
		return tuiImageRef{}, false
	}
	row := y - 2
	if row < 0 || row >= contentH {
		return tuiImageRef{}, false
	}
	offset := x - (leftW + 1)
	if offset < 0 || offset >= rightW {
		return tuiImageRef{}, false
	}
	lines, hits := m.allMessageLinesWithImages(rightW)
	start, _, _ := m.messageWindow(len(lines), contentH)
	hit, ok := hits[start+row]
	if !ok {
		return tuiImageRef{}, false
	}
	return hit.Ref, true
}

func (m *TUI) openImage(ref tuiImageRef) (tea.Model, tea.Cmd) {
	m.imageCursor = ref.Index
	preview := m.preview
	if preview == nil {
		preview = launchImagePreview
	}
	if path := m.imagePaths[ref.URL]; path != "" {
		if _, err := os.Stat(path); err == nil {
			m.msg = "正在打开图片…"
			return m, preview(path)
		}
	}
	if m.imageLoading {
		return m, nil
	}
	m.imageLoading = true
	m.msg = "正在加载图片…"
	return m, m.loadImage(ref.URL)
}

func (m *TUI) loadImage(url string) tea.Cmd {
	return func() tea.Msg {
		var res ImageResult
		err := CallOnce(m.ctx, m.state, "image", map[string]string{"url": url}, &res)
		if err != nil && strings.Contains(err.Error(), `unknown method "image"`) {
			err = fmt.Errorf("daemon 版本过旧，请退出 TUI 后重新运行 golder-feishu up")
		}
		return tuiImageMsg{url: url, res: res, er: err}
	}
}

func (m *TUI) storeImageFile(url string, res ImageResult) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		return "", fmt.Errorf("decode image: %w", err)
	}
	if len(raw) < 8 || string(raw[:8]) != "\x89PNG\r\n\x1a\n" {
		return "", fmt.Errorf("image preview is not PNG")
	}
	dir := filepath.Join(m.state.Dir, "cache", "images")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create image cache: %w", err)
	}
	sum := sha256.Sum256([]byte(url))
	path := filepath.Join(dir, hex.EncodeToString(sum[:12])+".png")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return "", fmt.Errorf("write image preview: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("write image preview: %w", err)
	}
	return path, nil
}

func launchImagePreview(path string) tea.Cmd {
	return func() tea.Msg {
		cmd := imageOpenCommand(path)
		if err := cmd.Start(); err != nil {
			return tuiPreviewDoneMsg{path: path, er: fmt.Errorf("打开图片失败: %w（文件: %s）", err, path)}
		}
		go func() { _ = cmd.Wait() }()
		return tuiPreviewDoneMsg{path: path}
	}
}

func imageOpenCommand(path string) *exec.Cmd {
	name, args := imageOpenArgs(runtime.GOOS, path)
	return exec.Command(name, args...)
}

func imageOpenArgs(goos, path string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{path}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", path}
	default:
		return "xdg-open", []string{path}
	}
}

func (m *TUI) messagePane(rightW, contentH int) ([]string, messageScrollInfo) {
	cells := make([]string, maxInt(contentH, 0))
	if contentH <= 0 {
		return cells, messageScrollInfo{}
	}
	lines := m.allMessageLines(rightW)
	start, up, maxUp := m.messageWindow(len(lines), contentH)
	contentW := m.messageContentWidth(rightW)
	barW := rightW - contentW

	thumbTop, thumbH := 0, 0
	if barW > 0 && maxUp > 0 {
		thumbH = (contentH * contentH) / len(lines)
		if thumbH < 1 {
			thumbH = 1
		}
		if thumbH > contentH {
			thumbH = contentH
		}
		span := contentH - thumbH
		if span > 0 {
			thumbTop = (start*span + maxUp/2) / maxUp
		}
	}
	for r := 0; r < contentH; r++ {
		line := ""
		if idx := start + r; idx >= 0 && idx < len(lines) {
			line = lines[idx]
		}
		cell := padDisplay(line, contentW)
		if barW > 0 {
			glyph := " "
			style := styleDim
			if maxUp > 0 {
				if r >= thumbTop && r < thumbTop+thumbH {
					glyph = "█"
					style = styleOpened
				} else {
					glyph = "│"
				}
			}
			cell += style.Render(glyph)
		}
		cells[r] = cell
	}
	return cells, messageScrollInfo{maxUp: maxUp, up: up}
}

func (m *TUI) composerBox() []string {
	_, _, _, leftW, rightW := m.layoutMetrics()
	width := rightW
	if width < 1 {
		width = maxInt(m.width-leftW-1, 1)
	}
	var rows []string
	if width < 4 {
		rows = []string{
			clipDisplay("输入消息", maxInt(width, 1)),
			clipDisplay("按 i 输入", maxInt(width, 1)),
			strings.Repeat(" ", maxInt(width, 1)),
		}
	} else {
		border := styleDim
		if m.composing {
			border = styleOpened
		}
		innerW := width - 2
		label := " 输入消息 "
		labelW := lipgloss.Width(label)
		var top string
		if width >= labelW+3 {
			top = border.Render("╭─") + stylePaneTitle.Render(label) +
				border.Render(strings.Repeat("─", width-labelW-3)+"╮")
		} else {
			top = border.Render("╭" + strings.Repeat("─", innerW) + "╮")
		}
		contentW := innerW - 2
		if contentW < 1 {
			contentW = innerW
		}
		content := m.composerText(contentW)
		var mid string
		if innerW >= 3 {
			mid = border.Render("│") + " " + padDisplay(content, contentW) + " " + border.Render("│")
		} else {
			mid = border.Render("│") + padDisplay(content, innerW) + border.Render("│")
		}
		bottom := border.Render("╰" + strings.Repeat("─", innerW) + "╯")
		rows = []string{top, mid, bottom}
	}
	prefix := strings.Repeat(" ", maxInt(leftW, 0)) + styleDim.Render("│")
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, padDisplay(clipDisplay(prefix+row, m.width), m.width))
	}
	return out
}

func (m *TUI) composerText(width int) string {
	if width < 1 {
		width = 1
	}
	if m.composing {
		view, _ := textInputDisplay(m.input)
		hint := composerSendHint
		hintW := lipgloss.Width(hint)
		if hintW+2 < width {
			if lipgloss.Width(view) > width-hintW-2 {
				view = clipDisplay(m.input.Prompt+m.input.Value(), maxInt(width-hintW-2, 1))
			}
			gap := width - lipgloss.Width(view) - hintW
			return view + strings.Repeat(" ", maxInt(gap, 1)) + styleDim.Render(hint)
		}
		if lipgloss.Width(view) > width {
			return clipDisplay(m.input.Prompt+m.input.Value(), width)
		}
		return padDisplay(view, width)
	}
	prompt := "✎ 按 i 输入飞书消息…"
	if len(m.chats) == 0 {
		prompt = "✎ 暂无会话，先打开左侧会话后按 i 输入"
	}
	hint := "i 输入"
	if lipgloss.Width(prompt)+lipgloss.Width(hint)+2 <= width {
		gap := width - lipgloss.Width(prompt) - lipgloss.Width(hint)
		return styleDim.Render(prompt) + strings.Repeat(" ", maxInt(gap, 1)) + styleDim.Render(hint)
	}
	return styleDim.Render(clipDisplay(prompt, width))
}

func (m *TUI) statusLine() string {
	text := "等待操作"
	if m.msg != "" {
		text = m.msg
	}
	if m.err != nil {
		return styleErr.Render(clipDisplay("错误: "+m.err.Error(), maxInt(m.width, 10)))
	}
	if m.status.Message != "" {
		text = m.status.Message + " · " + text
	}
	return clipDisplay(text, maxInt(m.width, 10))
}

// paneWidths splits the terminal into a conversation list on the left, a
// one-column divider, and the conversation messages on the right.
func paneWidths(total int) (int, int) {
	if total < 20 {
		left := maxInt(total/3, 1)
		return left, maxInt(total-left-1, 1)
	}
	left := total / 4
	if left < 20 {
		left = 20
	}
	if left > 36 {
		left = 36
	}
	if left > total-14 {
		left = maxInt(10, total/2-1)
	}
	return left, total - left - 1
}

// padDisplay right-pads a single-line cell to n display columns. The cell may
// contain ANSI styling; lipgloss.Width ignores escape sequences.
func padDisplay(s string, n int) string {
	if n <= 0 {
		return ""
	}
	w := lipgloss.Width(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

// wrapDisplay wraps a message body to n display columns, preserving explicit
// line breaks and double-width characters.
func wrapDisplay(s string, n int) []string {
	if n < 1 {
		n = 1
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		var line strings.Builder
		w := 0
		for _, r := range para {
			rw := lipgloss.Width(string(r))
			if w+rw > n && line.Len() > 0 {
				out = append(out, line.String())
				line.Reset()
				w = 0
			}
			line.WriteRune(r)
			w += rw
		}
		if line.Len() > 0 {
			out = append(out, line.String())
		}
	}
	return out
}

func isClickableURL(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://")
}

func sanitizeHyperlinkURL(raw string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// wrapHyperlinkLines wraps a URL into display-width chunks and wraps every
// chunk with OSC 8 so it stays clickable even when it crosses lines.
func wrapHyperlinkLines(rawURL string, width int) []string {
	display := sanitizeHyperlinkURL(rawURL)
	if display == "" {
		return nil
	}
	target := sanitizeHyperlinkURL(rawURL)
	segments := wrapDisplay(display, width)
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		out = append(out, "\x1b]8;;"+target+"\x07"+seg+"\x1b]8;;\x07")
	}
	return out
}

func clipDisplay(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw > n-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String() + "…"
}

func padToHeight(frame string, h int) string {
	if h <= 0 {
		return strings.TrimSuffix(frame, "\n")
	}
	frame = strings.TrimSuffix(frame, "\n")
	lines := strings.Count(frame, "\n") + 1
	if lines > h {
		return strings.Join(strings.Split(frame, "\n")[:h], "\n")
	}
	return frame + strings.Repeat("\n", h-lines)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

package necli

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Action is what a key asks the model to do. Keeping the mapping separate from
// Update makes it testable without a terminal: a table test feeds a KeyMsg.
type Action int

const (
	ActNone Action = iota
	ActQuit
	ActHelp
	ActTab
	ActView1
	ActView2
	ActView3
	ActView4
	ActUp
	ActDown
	ActFirst
	ActLast
	ActPageUp
	ActPageDown
	ActPause
	ActNext
	ActPrev
	ActVolUp
	ActVolDown
	ActSearch
	ActRoamAgain
	ActLike
	ActRepeat
	ActEscape
	ActSubmit
)

// keyAction maps one key press to one action.
func keyAction(msg tea.KeyMsg) Action {
	switch msg.Type {
	case tea.KeyCtrlC:
		return ActQuit
	case tea.KeyEsc:
		return ActEscape
	case tea.KeyTab:
		return ActTab
	case tea.KeyUp:
		return ActUp
	case tea.KeyDown:
		return ActDown
	case tea.KeyPgUp:
		return ActPageUp
	case tea.KeyPgDown:
		return ActPageDown
	case tea.KeyEnter:
		return ActSubmit
	case tea.KeySpace:
		return ActPause
	}
	if msg.String() == "G" {
		return ActLast
	}
	switch strings.ToLower(msg.String()) {
	case "q":
		return ActQuit
	case "?":
		return ActHelp
	case "1":
		return ActView1
	case "2":
		return ActView2
	case "3":
		return ActView3
	case "4":
		return ActView4
	case "j":
		return ActDown
	case "k":
		return ActUp
	case "g":
		return ActFirst
	case "n":
		return ActNext
	case "p":
		return ActPrev
	case "r":
		return ActRoamAgain
	case "l":
		return ActLike
	case "m":
		return ActRepeat
	case "+", "=":
		return ActVolUp
	case "-":
		return ActVolDown
	case "/":
		return ActSearch
	}
	return ActNone
}

// clickTarget is the semantic meaning of a click at one cell.
type clickTarget int

const (
	ClickNone clickTarget = iota
	ClickTab
	ClickList
	ClickPlayPause
	ClickPrev
	ClickNext
	ClickVolumeBar
	ClickHeart
	ClickVolDown
	ClickVolUp
	ClickReroll
	ClickRepeat
	ClickSearchBox
)

// layout describes where each fixed element sits, so a click is resolved by
// geometry rather than by parsing the rendered string.
type layout struct {
	width, height int
	listTop       int
	listHeight    int
	tabsRow       int
	controlRow    int
	searchRow     int
	prevStart     int
	prevWidth     int
	playStart     int
	playWidth     int
	nextStart     int
	nextWidth     int
	repeatStart   int
	repeatWidth   int
	volumeStart   int
	volumeWidth   int
	heartStart    int
	heartWidth    int
	volDownStart  int
	volDownWidth  int
	volUpStart    int
	volUpWidth    int
	rerollStart   int
	rerollWidth   int
}

func (l layout) hit(x, y int) clickTarget {
	if y == l.tabsRow {
		// Four fixed-width (10-cell) tabs.
		if x < 40 {
			return ClickTab
		}
		return ClickNone
	}
	if y == l.controlRow {
		switch {
		case x >= l.prevStart && x < l.prevStart+l.prevWidth:
			return ClickPrev
		case x >= l.playStart && x < l.playStart+l.playWidth:
			return ClickPlayPause
		case x >= l.nextStart && x < l.nextStart+l.nextWidth:
			return ClickNext
		case x >= l.repeatStart && x < l.repeatStart+l.repeatWidth:
			return ClickRepeat
		case x >= l.volumeStart && x < l.volumeStart+l.volumeWidth:
			return ClickVolumeBar
		case x >= l.heartStart && x < l.heartStart+1:
			return ClickHeart
		case x >= l.volDownStart && x < l.volDownStart+l.volDownWidth:
			return ClickVolDown
		case x >= l.volUpStart && x < l.volUpStart+l.volUpWidth:
			return ClickVolUp
		case x >= l.rerollStart && x < l.rerollStart+l.rerollWidth:
			return ClickReroll
		}
		return ClickNone
	}
	if y == l.searchRow {
		return ClickSearchBox
	}
	if y >= l.listTop && y < l.listTop+l.listHeight {
		return ClickList
	}
	return ClickNone
}

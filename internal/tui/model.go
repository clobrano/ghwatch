// Package tui is the tabbed terminal UI: one tab per watched item, each
// listing every check. All shared state lives in the daemon; the TUI only
// keeps per-client UI state (active tab, selection, scroll).
package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clobrano/ghwatch/internal/ipc"
	"github.com/clobrano/ghwatch/internal/model"
)

// Backend performs the side effects the TUI asks for.
type Backend interface {
	// Send delivers a command to the daemon; the outcome comes back
	// through Model.Result.
	Send(cmd ipc.Command)
	// Open opens a URL in the browser.
	Open(url string) error
	// Copy puts text on the clipboard.
	Copy(text string) error
	// Edit lets the user edit text in their editor and returns the result.
	Edit(text string) (string, error)
}

type mode int

const (
	modeNormal mode = iota
	modeAdd
	modeFind
	modeEvents
	modeHelp
	modeConfirm
	modeReview
	modeSort
)

// Model is the TUI state. It is not safe for concurrent use: the event
// loop owns it.
type Model struct {
	backend Backend
	now     func() time.Time
	// Color enables ANSI styles.
	Color bool

	snap      *model.Snapshot
	connected bool

	active    string // ID of the selected PR
	activeIdx int    // its index, to stay in place if it disappears
	// inPR is set while the selected PR's view is shown, instead of the
	// PR list.
	inPR bool
	sel  map[string]selection // selected check per item
	top  map[string]int       // first visible check per item

	mode       mode
	input      []rune
	findSel    int
	evSel      int
	confirmMsg string
	confirmCmd ipc.Command
	pendingG   bool
	pendingZ   bool // z pressed: zz, zt and zb scroll the list
	reviewSel  int  // selected verdict in the review panel
	sortSel    int  // selected field in the sort picker
	// sortField and sortDesc order the PR list inside its groups: by
	// watchlist order (""), name, title or author.
	sortField string
	sortDesc  bool
	align     string // "z", "t" or "b": scroll on the next frame

	flash      string
	flashErr   bool
	flashUntil time.Time

	quit bool

	// pinned holds the belled checks of the item pinnedID, as they were
	// when its tab was opened: they lead their groups. Toggling a bell
	// does not move a job under the cursor; the order catches up the next
	// time the tab is opened.
	pinnedID      string
	pinned        map[string]bool
	pinnedThreads map[string]bool
	// shownReadAt is the comments' read mark when the tab pinnedID was
	// opened: newer comments show as new for the whole visit.
	shownReadAt time.Time

	// view is the list shown: viewChecks or viewComments.
	view int
	csel map[string]selection // selected comment thread per item
	// drafts holds replies not posted yet, by item ID, NUL, thread ID: a
	// declined or failed reply reopens with its text.
	drafts map[string]string
	// listW is the width the comments list was last drawn at: comment
	// text wraps, and the cursor moves, by its lines.
	listW int
	// noticeAt is when the daemon's last notice shown was made.
	noticeAt time.Time
	// helpPage is the help panel's page: 0 keys, 1 legend.
	helpPage int
	// expanded holds the threads (item ID, NUL, thread ID) showing all
	// their comments.
	expanded map[string]bool
	// readSent holds, per item, the latest comment this client already
	// marked read, so it asks the daemon once per change.
	readSent map[string]time.Time

	// seenSent holds the items this client already marked seen, so it asks
	// the daemon once per change.
	seenSent map[string]bool
}

// NewModel returns an empty model.
func NewModel(b Backend) *Model {
	// The comments list comes first, as in the list title.
	return &Model{backend: b, now: time.Now, sel: map[string]selection{}, csel: map[string]selection{}, top: map[string]int{}, Color: true, view: viewComments}
}

// markSeen tells the daemon the user looked at the selected PR: any key
// pressed while its view is shown counts.
func (m *Model) markSeen() {
	it := m.current()
	if it == nil || !m.inPR || !it.Unseen || !m.connected || m.quit {
		return
	}
	if m.seenSent == nil {
		m.seenSent = map[string]bool{}
	}
	if m.seenSent[it.ID] {
		return
	}
	m.seenSent[it.ID] = true
	m.backend.Send(ipc.Command{Op: ipc.OpSeen, ID: it.ID})
}

// Quit reports whether the user asked to leave.
func (m *Model) Quit() bool { return m.quit }

func (m *Model) items() []model.Item {
	if m.snap == nil {
		return nil
	}
	return m.snap.Items
}

// SetSnapshot replaces the displayed state.
func (m *Model) SetSnapshot(s *model.Snapshot) {
	// A notice newer than the last one seen shows as a message; the one a
	// TUI finds at start is old news.
	if s != nil && s.NoticeAt.After(m.noticeAt) {
		if m.snap != nil && s.Notice != "" {
			m.setFlash(s.Notice, false)
		}
		m.noticeAt = s.NoticeAt
	}
	m.snap = s
	if s != nil {
		for _, it := range s.Items {
			if !it.Unseen {
				delete(m.seenSent, it.ID)
			}
		}
	}
	items := m.items()
	if len(items) == 0 {
		m.active, m.activeIdx, m.inPR = "", 0, false
		return
	}
	for i, it := range items {
		if it.ID == m.active {
			m.activeIdx = i
			return
		}
	}
	// The selected PR is gone: back to the list, at the same position. On
	// the first snapshot, the list starts at its top row.
	if m.active == "" {
		m.activeIdx = m.order()[0]
	} else {
		m.inPR = false
	}
	m.activeIdx = min(max(m.activeIdx, 0), len(items)-1)
	m.active = items[m.activeIdx].ID
}

// SetConnected records the daemon connection state.
func (m *Model) SetConnected(ok bool) { m.connected = ok }

// Result shows the outcome of a command.
// Done shows the outcome of a command sent with Backend.Send; a posted
// reply's draft is discarded.
func (m *Model) Done(cmd ipc.Command, info string, err error) {
	if cmd.Op == ipc.OpReply && err == nil {
		delete(m.drafts, cmd.ID+"\x00"+cmd.Thread)
	}
	if cmd.Op == ipc.OpReview && err == nil {
		delete(m.drafts, cmd.ID+"\x00"+reviewDraft)
	}
	m.Result(info, err)
}

// Result shows the outcome of a command.
func (m *Model) Result(info string, err error) {
	if err != nil {
		m.setFlash(err.Error(), true)
	} else if info != "" {
		m.setFlash(info, false)
	}
}

func (m *Model) setFlash(s string, isErr bool) {
	m.flash, m.flashErr, m.flashUntil = s, isErr, m.now().Add(4*time.Second)
}

func (m *Model) current() *model.Item {
	items := m.items()
	if len(items) == 0 {
		return nil
	}
	return &items[m.activeIdx]
}

func (m *Model) setActive(i int) {
	items := m.items()
	if len(items) == 0 {
		return
	}
	i = min(max(i, 0), len(items)-1)
	m.activeIdx, m.active = i, items[i].ID
	m.pinnedID = "" // opening a tab catches up its order with the bells

}

// selection remembers the selected check by identity, so it follows the
// check when it moves to another group. idx is the fallback when the check
// is gone (for example after a new push).
type selection struct {
	key string
	idx int
}

// Check groups, in display order.
const (
	groupQueue = iota
	groupFailed
	groupRunning
	groupPassed
	groupCancelled
)

var groupNames = [...]string{"Merge queue", "Failed", "Running", "Passed", "Cancelled"}

// checkGroup puts a check in its display group. Pending checks have not
// finished, so they go with the running ones; skipped ones need nothing,
// so they go with the passed ones.
func checkGroup(s model.State) int {
	switch s {
	case model.Queued:
		return groupQueue
	case model.Failed:
		return groupFailed
	case model.Running, model.Pending:
		return groupRunning
	case model.Cancelled:
		return groupCancelled
	}
	return groupPassed
}

// grouped returns checks in display order: failed, running, passed, then
// cancelled. Within a group, pinned checks come first; otherwise checks
// keep the daemon's first-seen order.
func grouped(checks []model.Check, pinned map[string]bool) []model.Check {
	out := append([]model.Check(nil), checks...)
	sort.SliceStable(out, func(i, j int) bool {
		gi, gj := checkGroup(out[i].State), checkGroup(out[j].State)
		if gi != gj {
			return gi < gj
		}
		return pinned[out[i].Name] && !pinned[out[j].Name]
	})
	return out
}

// pinnedChecks returns the checks leading their groups for it: its belled
// checks, taken when its tab was opened and kept while it stays open.
func (m *Model) pinnedChecks(it *model.Item) map[string]bool {
	m.visit(it)
	return m.pinned
}

// queueRow is the list row standing for an item's merge queue entry: it
// can be selected and opened like a check, but exists only in the view.
func queueRow(q *model.MergeQueue) model.Check {
	return model.Check{Name: "merge queue", Source: "GitHub", State: model.Queued, URL: q.URL}
}

// listed returns the rows of an item's check list: its merge queue entry,
// when it is queued, then its checks grouped.
func (m *Model) listed(it *model.Item) []model.Check {
	out := grouped(it.Checks, m.pinnedChecks(it))
	if q := it.MergeQueue; q != nil {
		out = append([]model.Check{queueRow(q)}, out...)
	}
	return out
}

// selIndex returns the index of the selected check in checks (display order).
func (m *Model) selIndex(id string, checks []model.Check) int {
	s := m.sel[id]
	if s.key != "" {
		for i, c := range checks {
			if c.Key() == s.key {
				return i
			}
		}
	}
	return min(max(s.idx, 0), len(checks)-1)
}

func (m *Model) selected() (*model.Item, *model.Check) {
	it := m.current()
	if it == nil {
		return nil, nil
	}
	checks := m.listed(it)
	if len(checks) == 0 {
		return it, nil
	}
	return it, &checks[m.selIndex(it.ID, checks)]
}

func (m *Model) moveCheck(delta int) {
	it := m.current()
	if it == nil {
		return
	}
	checks := m.listed(it)
	if len(checks) == 0 {
		return
	}
	i := min(max(m.selIndex(it.ID, checks)+delta, 0), len(checks)-1)
	m.sel[it.ID] = selection{key: checks[i].Key(), idx: i}
}

// move moves the selection in the list shown.
func (m *Model) move(delta int) {
	if !m.inPR {
		m.stepPR(delta)
		return
	}
	if m.view == viewComments {
		m.moveThread(delta, false)
	} else {
		m.moveCheck(delta)
	}
}

// moveGroup moves the selection to the first job of the next group, or
// (delta < 0) to the first job of its group, then of the previous one.
func (m *Model) moveGroup(delta int) {
	it := m.current()
	if it == nil {
		return
	}
	checks := m.listed(it)
	if len(checks) == 0 {
		return
	}
	i := m.selIndex(it.ID, checks)
	g := checkGroup(checks[i].State)
	switch {
	case delta > 0:
		for j := i + 1; j < len(checks); j++ {
			if checkGroup(checks[j].State) != g {
				i = j
				break
			}
		}
	default:
		start := i
		for start > 0 && checkGroup(checks[start-1].State) == g {
			start--
		}
		if start == i && start > 0 { // already first: the previous group
			start--
			for start > 0 && checkGroup(checks[start-1].State) == checkGroup(checks[i-1].State) {
				start--
			}
		}
		i = start
	}
	m.sel[it.ID] = selection{key: checks[i].Key(), idx: i}
}

func (m *Model) send(cmd ipc.Command) {
	if !m.connected {
		m.setFlash("disconnected from the daemon; try again when connected", true)
		return
	}
	m.backend.Send(cmd)
}

// Key handles one key press.
func (m *Model) Key(k string) {
	defer m.markRead()
	defer m.markSeen()
	switch m.mode {
	case modeAdd:
		m.keyInput(k, func(s string) {
			if s = strings.TrimSpace(s); s != "" {
				m.send(ipc.Command{Op: ipc.OpAdd, ID: s})
				m.setFlash("adding "+s+"…", false)
			}
		})
	case modeFind:
		m.keyFind(k)
	case modeEvents:
		m.keyEvents(k)
	case modeReview:
		m.keyReview(k)
	case modeSort:
		m.keySort(k)
	case modeHelp:
		// tab flips between the keys and the legend; any other key closes.
		switch k {
		case kTab, kShiftTab, kLeft, kRight, "h", "l":
			m.helpPage = 1 - m.helpPage
		default:
			m.mode = modeNormal
		}
	case modeConfirm:
		m.mode = modeNormal
		if k == "y" || k == "Y" {
			m.send(m.confirmCmd)
		}
	default:
		m.keyNormal(k)
	}
}

func (m *Model) keyNormal(k string) {
	if m.pendingG {
		m.pendingG = false
		switch k {
		case "t":
			m.stepPR(1)
		case "T":
			m.stepPR(-1)
		case "g":
			m.move(-1 << 20)
		}
		return
	}
	if m.pendingZ {
		m.pendingZ = false
		if k == "z" || k == "t" || k == "b" {
			m.align = k
		}
		return
	}
	if !m.inPR && !listKeys[k] {
		return // keys of a PR's view do nothing on the list
	}
	switch k {
	case "q", kCtrlC:
		m.quit = true
	case kEnter:
		if !m.inPR {
			m.openPR()
			return
		}
		m.openSelected()
	case kEsc:
		m.inPR = false
	case "h", kLeft, kShiftTab:
		m.stepPR(-1)
	case "l", kRight, kTab:
		m.stepPR(1)
	case "g":
		m.pendingG = true
	case "z":
		m.pendingZ = true
	case "j", kDown:
		m.move(1)
	case "k", kUp:
		m.move(-1)
	case kPgDown:
		m.move(10)
	case kPgUp:
		m.move(-10)
	case "G", kEnd:
		m.move(1 << 20)
	case kHome:
		m.move(-1 << 20)
	case "v":
		m.view = 1 - m.view
	case "J", "K":
		// Bigger jumps: comment by comment (thread by thread when
		// folded), or group by group in the checks list.
		delta := 1
		if k == "K" {
			delta = -1
		}
		switch {
		case !m.inPR:
			m.stepPRGroup(delta)
		case m.view == viewComments:
			m.moveThread(delta, true)
		default:
			m.moveGroup(delta)
		}
	case "e":
		if m.view == viewComments {
			m.toggleThread()
		} else {
			m.setFlash("e expands a comment thread: press v to see them", true)
		}
	case "o":
		if it := m.current(); it != nil {
			m.open(it.URL)
		}
	case "y":
		if it := m.current(); it != nil {
			m.copy(it.URL)
		}
	case "Y":
		if m.view == viewComments {
			if l := m.selectedLink(); l != "" {
				m.copy(l)
			}
		} else if _, c := m.selected(); c != nil {
			m.copy(c.URL)
		}
	case "n":
		if it := m.current(); it != nil {
			on := !it.Alerts
			m.send(ipc.Command{Op: ipc.OpAlerts, ID: it.ID, On: &on})
		}
	case "b":
		if m.view == viewComments {
			if it, t := m.selectedThread(); t != nil {
				on := !it.WatchingThread(t.ID)
				m.send(ipc.Command{Op: ipc.OpThreadAlerts, ID: it.ID, Thread: t.ID, On: &on})
			}
		} else if it, c := m.selected(); c != nil && c.State == model.Queued {
			m.setFlash("the merge queue has no bell of its own; n covers the merge", true)
		} else if c != nil {
			on := !it.Watching(c.Name)
			m.send(ipc.Command{Op: ipc.OpCheckAlerts, ID: it.ID, Check: c.Name, On: &on})
		}
	case "m":
		if it := m.current(); it != nil {
			if !it.HasAlerts() {
				m.setFlash("no alerts to mute on this PR (n, b set them)", true)
			} else {
				on := !it.Muted
				m.send(ipc.Command{Op: ipc.OpMuteItem, ID: it.ID, On: &on})
			}
		}
	case "c":
		if it := m.current(); it != nil {
			if !it.HasAlerts() {
				m.setFlash("no alerts set on this PR", true)
			} else {
				m.confirm("Clear all alerts and bells of "+ref(*it)+"?", ipc.Command{Op: ipc.OpClearAlerts, ID: it.ID})
			}
		}
	case "N":
		m.mode, m.evSel = modeEvents, 0
	case "a":
		m.mode, m.input = modeAdd, nil
	case "d":
		if it := m.current(); it != nil {
			m.confirm("Unwatch "+ref(*it)+" in every client?", ipc.Command{Op: ipc.OpUnwatch, ID: it.ID})
		}
	case "p":
		m.send(ipc.Command{Op: ipc.OpPoll})
	case "s":
		if !m.inPR {
			m.openSort() // on the list, s sorts it, like jira-tabbed-tui
			return
		}
		if it := m.current(); it != nil {
			if !m.connected {
				m.setFlash("disconnected from the daemon; try again when connected", true)
				return
			}
			m.mode, m.reviewSel = modeReview, 0
		}
	case "r":
		if m.view == viewComments {
			m.reply()
		} else {
			m.setFlash("r replies to a comment thread: press v to see them", true)
		}
	case "R":
		if m.inPR && m.view == viewComments {
			m.resolve()
		} else if it := m.current(); it != nil {
			if _, failed := model.Progress(it.Checks); failed == 0 {
				m.setFlash("no failed checks to re-run", true)
			} else {
				m.confirm("Re-run the failed CI of "+ref(*it)+"?", ipc.Command{Op: ipc.OpRetest, ID: it.ID})
			}
		}
	case "/":
		m.mode, m.input, m.findSel = modeFind, nil, 0
	case "?":
		m.mode, m.helpPage = modeHelp, 0
	}
}

// listKeys are the keys that work on the PR list: moving, opening, and
// those acting on the selected PR as a whole.
var listKeys = map[string]bool{
	"q": true, kCtrlC: true, kEnter: true, "g": true, "z": true,
	"j": true, "k": true, kDown: true, kUp: true, kPgDown: true, kPgUp: true,
	"G": true, kEnd: true, kHome: true, "J": true, "K": true,
	"o": true, "y": true, "n": true, "m": true, "c": true, "N": true,
	"a": true, "d": true, "p": true, "s": true, "R": true, "/": true, "?": true,
}

// openSelected opens the selected comment, or job, in the browser.
func (m *Model) openSelected() {
	if m.view == viewComments {
		if l := m.selectedLink(); l != "" {
			m.open(l)
		}
	} else if _, c := m.selected(); c != nil {
		m.open(c.URL)
	}
}

// reply opens the user's editor on a reply to the selected thread (on the
// conversation, a new comment on the PR), then asks before posting it.
func (m *Model) reply() {
	it, t := m.selectedThread()
	if t == nil {
		return
	}
	if !m.connected {
		m.setFlash("disconnected from the daemon; try again when connected", true)
		return
	}
	if m.drafts == nil {
		m.drafts = map[string]string{}
	}
	k := it.ID + "\x00" + t.ID
	text, err := m.backend.Edit(m.drafts[k])
	if err != nil {
		m.setFlash(err.Error(), true)
		return
	}
	if text = strings.TrimSpace(text); text == "" {
		delete(m.drafts, k)
		m.setFlash("nothing written: no reply posted", false)
		return
	}
	m.drafts[k] = text
	what := "Reply on " + t.Name()
	if t.ID == model.ConversationID {
		what = "Comment on " + ref(*it)
	}
	lines := plural(strings.Count(text, "\n")+1, "line")
	m.confirm(fmt.Sprintf("%s (%s)?", what, lines), ipc.Command{Op: ipc.OpReply, ID: it.ID, Thread: t.ID, Body: text})
}

// listName names the list shown, as help sections do.
func (m *Model) listName() string {
	if !m.inPR {
		return "prs"
	}
	if m.view == viewComments {
		return "comments"
	}
	return "checks"
}

// reviewDraft is the drafts key, after the item ID, of a review's text:
// not a thread ID, which never starts with NUL.
const reviewDraft = "\x00review"

// verdict is a choice of the review panel.
type verdict struct{ key, verdict, label string }

// verdicts lists the reviews the user can submit on it: only comments on
// their own PR, as GitHub allows.
func verdicts(it *model.Item) []verdict {
	if it.Review.Own {
		return []verdict{{"c", model.ReviewComment, "comment"}}
	}
	return []verdict{
		{"a", model.ReviewApprove, "approve"},
		{"c", model.ReviewComment, "comment"},
		{"x", model.ReviewRequestChanges, "request changes"},
	}
}

func (m *Model) keyReview(k string) {
	it := m.current()
	if it == nil {
		m.mode = modeNormal
		return
	}
	vs := verdicts(it)
	switch k {
	case "j", kDown, kTab:
		m.reviewSel = (m.reviewSel + 1) % len(vs)
	case "k", kUp, kShiftTab:
		m.reviewSel = (m.reviewSel - 1 + len(vs)) % len(vs)
	case kEnter, " ":
		m.mode = modeNormal
		m.review(it, vs[min(m.reviewSel, len(vs)-1)])
	case kEsc, "q", "s":
		m.mode = modeNormal
	default:
		for _, v := range vs {
			if k == v.key {
				m.mode = modeNormal
				m.review(it, v)
			}
		}
	}
}

// review opens the user's editor on the text of a review of it, then asks
// before submitting it. Only an approval may go without text.
func (m *Model) review(it *model.Item, v verdict) {
	if m.drafts == nil {
		m.drafts = map[string]string{}
	}
	k := it.ID + "\x00" + reviewDraft
	text, err := m.backend.Edit(m.drafts[k])
	if err != nil {
		m.setFlash(err.Error(), true)
		return
	}
	cmd := ipc.Command{Op: ipc.OpReview, ID: it.ID, Verdict: v.verdict}
	what := map[string]string{
		model.ReviewApprove:        "Approve ",
		model.ReviewComment:        "Submit a review commenting on ",
		model.ReviewRequestChanges: "Request changes on ",
	}[v.verdict] + ref(*it)
	if text = strings.TrimSpace(text); text == "" {
		delete(m.drafts, k)
		if v.verdict != model.ReviewApprove {
			m.setFlash("nothing written: no review submitted", false)
			return
		}
		what += " without a comment"
	} else {
		m.drafts[k], cmd.Body = text, text
		what += " (" + plural(strings.Count(text, "\n")+1, "line") + ")"
	}
	if it.Review.State == "pending" {
		what += ", with your pending review"
	}
	m.confirm(what+"?", cmd)
}

// resolve asks to resolve the selected review thread, or to unresolve it.
func (m *Model) resolve() {
	it, t := m.selectedThread()
	if t == nil {
		return
	}
	if t.ID == model.ConversationID {
		m.setFlash("the conversation cannot be resolved: select a thread on code", true)
		return
	}
	on, what := !t.Resolved, "Resolve "
	if t.Resolved {
		what = "Unresolve "
	}
	m.confirm(what+t.Name()+"?", ipc.Command{Op: ipc.OpResolve, ID: it.ID, Thread: t.ID, On: &on})
}

func (m *Model) confirm(msg string, cmd ipc.Command) {
	m.mode, m.confirmMsg, m.confirmCmd = modeConfirm, msg, cmd
}

func (m *Model) copy(url string) {
	if url == "" {
		m.setFlash("no link to copy", true)
		return
	}
	if err := m.backend.Copy(url); err != nil {
		m.setFlash(err.Error(), true)
		return
	}
	m.setFlash("copied "+url, false)
}

func (m *Model) open(url string) {
	if url == "" {
		m.setFlash("no link for this check", true)
		return
	}
	if err := m.backend.Open(url); err != nil {
		m.setFlash(err.Error(), true)
		return
	}
	m.setFlash("opening "+url, false)
}

// keyInput edits the input line; submit is called on enter.
func (m *Model) keyInput(k string, submit func(string)) bool {
	switch k {
	case kEsc, kCtrlC:
		m.mode = modeNormal
	case kEnter:
		m.mode = modeNormal
		submit(string(m.input))
	case kBackspace:
		if len(m.input) > 0 {
			m.input = m.input[:len(m.input)-1]
		}
	case kCtrlU:
		m.input = nil
	case kCtrlW:
		s := strings.TrimRight(string(m.input), " ")
		if i := strings.LastIndexAny(s, " /#"); i >= 0 {
			m.input = []rune(s[:i+1])
		} else {
			m.input = nil
		}
	default:
		if utf8.RuneCountInString(k) != 1 {
			return false
		}
		m.input = append(m.input, []rune(k)...)
	}
	return true
}

func (m *Model) keyFind(k string) {
	switch k {
	case kDown, kCtrlN, kTab:
		m.findSel++
		return
	case kUp, kCtrlP, kShiftTab:
		m.findSel = max(m.findSel-1, 0)
		return
	}
	before := string(m.input)
	m.keyInput(k, func(string) {
		it := m.current()
		if !m.inPR {
			order, matches := m.findPRs()
			if len(matches) > 0 {
				m.setActive(order[matches[min(m.findSel, len(matches)-1)]])
			}
			return
		}
		if m.view == viewComments {
			ts, matches := m.findThreads()
			if it != nil && len(matches) > 0 {
				i := matches[min(m.findSel, len(matches)-1)]
				m.csel[it.ID] = selection{key: ts[i].ID, idx: i}
			}
			return
		}
		checks, matches := m.findMatches()
		if it == nil || len(matches) == 0 {
			return
		}
		i := matches[min(m.findSel, len(matches)-1)]
		m.sel[it.ID] = selection{key: checks[i].Key(), idx: i}
	})
	if string(m.input) != before {
		m.findSel = 0
	}
}

// findMatches returns the current tab's job list (as displayed) and the
// indexes of the jobs whose name matches the find query, ignoring case,
// best first.
func (m *Model) findMatches() ([]model.Check, []int) {
	it := m.current()
	if it == nil {
		return nil, nil
	}
	checks := m.listed(it)
	q := strings.ToLower(string(m.input))
	type hit struct{ idx, score int }
	var hits []hit
	for i, c := range checks {
		if s, ok := fuzzy(q, strings.ToLower(c.Name)); ok {
			hits = append(hits, hit{i, s})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score < hits[b].score })
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = h.idx
	}
	return checks, out
}

// fuzzy reports whether q is a subsequence of s; lower scores are
// tighter matches.
func fuzzy(q, s string) (int, bool) {
	if q == "" {
		return 0, true
	}
	if i := strings.Index(s, q); i >= 0 {
		return i, true // contiguous matches rank first
	}
	score, last, qi := 1000, -1, 0
	qr := []rune(q)
	for i, r := range []rune(s) {
		if qi < len(qr) && r == qr[qi] {
			if last >= 0 {
				score += i - last - 1
			}
			last = i
			qi++
		}
	}
	return score, qi == len(qr)
}

func (m *Model) keyEvents(k string) {
	rows := len(model.EventTypes) + 1
	switch k {
	case "j", kDown, kTab:
		m.evSel = (m.evSel + 1) % rows
	case "k", kUp, kShiftTab:
		m.evSel = (m.evSel - 1 + rows) % rows
	case " ", "x", kEnter:
		if m.snap == nil {
			return
		}
		if m.evSel == len(model.EventTypes) {
			on := !m.snap.Settings.Mute
			m.send(ipc.Command{Op: ipc.OpMute, On: &on})
			return
		}
		e := model.EventTypes[m.evSel]
		m.send(ipc.Command{Op: ipc.OpEvents, Events: map[model.EventType]bool{e: !m.snap.Settings.Events[e]}})
	case kEsc, "q", "N":
		m.mode = modeNormal
	}
}

// ref is the short reference of an item, e.g. org/repo#123.
func ref(it model.Item) string {
	if it.Repo != "" && it.Number > 0 {
		return it.Repo + "#" + strconv.Itoa(it.Number)
	}
	return it.ID
}

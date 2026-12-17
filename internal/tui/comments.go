package tui

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clobrano/ghwatch/internal/ipc"
	"github.com/clobrano/ghwatch/internal/model"
)

// Lists a PR can show: its checks or its comment threads.
const (
	viewChecks = iota
	viewComments
)

// commentMark flags new comments.
func commentMark() string { return model.CommentIcon() }

// Comment thread groups, in display order.
const (
	groupNew = iota
	groupOpen
	groupResolved
)

var threadGroupNames = [...]string{"New", "Open", "Resolved"}

// visit records what the current visit of it's tab shows: its belled jobs
// and threads, which lead their groups, and its comments' read mark,
// below which comments are not new. Both are taken when the tab is opened
// and kept while it stays open, so the list does not move under the user
// as they ring bells or read.
func (m *Model) visit(it *model.Item) {
	if m.pinnedID == it.ID {
		if m.shownReadAt.IsZero() {
			m.shownReadAt = it.CommentsReadAt // comments fetched since
		}
		return
	}
	m.pinnedID, m.pinned, m.pinnedThreads = it.ID, map[string]bool{}, map[string]bool{}
	for _, name := range it.WatchedChecks {
		m.pinned[name] = true
	}
	for _, id := range it.WatchedThreads {
		m.pinnedThreads[id] = true
	}
	m.shownReadAt = it.CommentsReadAt
}

// readMark is the time comments of it must be newer than to show as new
// in this visit.
func (m *Model) readMark(it *model.Item) time.Time {
	m.visit(it)
	return m.shownReadAt
}

// threadGroup puts a thread in its display group.
func threadGroup(t model.Thread, readAt time.Time) int {
	switch {
	case t.NewSince(readAt) > 0:
		return groupNew
	case t.Resolved:
		return groupResolved
	}
	return groupOpen
}

// threads returns it's comment threads in display order: new, open, then
// resolved. Within a group, belled threads come first, then the
// conversation, then the most recently commented.
func (m *Model) threads(it *model.Item) []model.Thread {
	readAt := m.readMark(it)
	out := append([]model.Thread(nil), it.Threads...)
	last := func(t model.Thread) time.Time {
		if c := t.Last(); c != nil {
			return c.CreatedAt
		}
		return time.Time{}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ga, gb := threadGroup(a, readAt), threadGroup(b, readAt); ga != gb {
			return ga < gb
		}
		if pa, pb := m.pinnedThreads[a.ID], m.pinnedThreads[b.ID]; pa != pb {
			return pa
		}
		if ca, cb := a.ID == model.ConversationID, b.ID == model.ConversationID; ca != cb {
			return ca
		}
		return last(a).After(last(b))
	})
	return out
}

// cpos is a line the cursor can be on in the comments list: a thread's
// row, or a line of one of the comments of an expanded thread (its
// header, then the lines of its text).
type cpos struct {
	thread  int // index in the displayed threads
	comment int // index in the thread's comments; -1 for the thread's row
	line    int // line in the comment: 0 is its header, then its text
}

// head reports whether p starts a thread or a comment: where J/K land.
func (p cpos) head() bool { return p.line == 0 }

func (m *Model) isExpanded(it *model.Item, t model.Thread) bool {
	return m.expanded[it.ID+"\x00"+t.ID]
}

// bodyWidth is the width comment text wraps to in a w-wide list.
func bodyWidth(w int) int { return w - 9 }

// positions lists the cursor's lines in the comments list, in order. The
// lines of comment text follow the width the list was last drawn at.
func (m *Model) positions(it *model.Item, ts []model.Thread) []cpos {
	w := m.listW
	if w == 0 {
		w = 80
	}
	var out []cpos
	for i, t := range ts {
		out = append(out, cpos{i, -1, 0})
		if !m.isExpanded(it, t) {
			continue
		}
		for j, c := range t.Comments {
			n := len(wrap(c.Body, bodyWidth(w)))
			for l := 0; l <= n; l++ {
				out = append(out, cpos{i, j, l})
			}
		}
	}
	return out
}

// posKey identifies a line across refreshes: its thread's ID, plus the
// comment's ID and the line in it for a comment.
func posKey(ts []model.Thread, p cpos) string {
	if p.comment < 0 {
		return ts[p.thread].ID
	}
	return ts[p.thread].ID + "\x00" + ts[p.thread].Comments[p.comment].ID + "\x00" + strconv.Itoa(p.line)
}

// selPos returns the cursor's line in the comments list. When that line
// is gone (a shorter comment, a folded thread), the cursor falls back to
// the comment's header, then to its thread.
func (m *Model) selPos(it *model.Item, ts []model.Thread) cpos {
	ps := m.positions(it, ts)
	s := m.csel[it.ID]
	if s.key != "" {
		parts := strings.SplitN(s.key, "\x00", 3)
		for _, want := range []string{s.key, strings.Join(parts[:min(2, len(parts))], "\x00") + "\x000", parts[0]} {
			for _, p := range ps {
				if posKey(ts, p) == want {
					return p
				}
			}
		}
	}
	return ps[min(max(s.idx, 0), len(ps)-1)]
}

// selectedComment returns the cursor's thread, and the comment its line
// belongs to, if any: what enter, Y and r act on.
func (m *Model) selectedComment() (*model.Item, *model.Thread, *model.Comment) {
	it := m.current()
	if it == nil {
		return nil, nil, nil
	}
	ts := m.threads(it)
	if len(ts) == 0 {
		return it, nil, nil
	}
	p := m.selPos(it, ts)
	t := &ts[p.thread]
	if p.comment < 0 {
		return it, t, nil
	}
	return it, t, &t.Comments[p.comment]
}

func (m *Model) selectedThread() (*model.Item, *model.Thread) {
	it, t, _ := m.selectedComment()
	return it, t
}

// inThread reports whether the cursor is inside an expanded thread:
// on its row or one of its comments. J/K then go comment by comment.
func (m *Model) inThread() bool {
	it, t := m.selectedThread()
	return t != nil && m.isExpanded(it, *t)
}

// selectedLink is where enter and Y go: the comment under the cursor, or
// the thread's latest.
func (m *Model) selectedLink() string {
	_, t, c := m.selectedComment()
	switch {
	case c != nil && c.URL != "":
		return c.URL
	case t != nil:
		return t.Link()
	}
	return ""
}

// selectThread puts the cursor on the row of the thread with index i in
// the displayed list.
func (m *Model) selectThread(it *model.Item, ts []model.Thread, i int) {
	ps := m.positions(it, ts)
	for n, p := range ps {
		if p.thread == i && p.comment < 0 {
			m.csel[it.ID] = selection{key: ts[i].ID, idx: n}
			return
		}
	}
}

// moveThread moves the cursor by delta lines: thread rows, and inside an
// expanded thread each line of its comments. With heads, it moves by
// heads instead: thread rows and comment headers (J/K).
func (m *Model) moveThread(delta int, heads bool) {
	it := m.current()
	if it == nil {
		return
	}
	ts := m.threads(it)
	if len(ts) == 0 {
		return
	}
	ps := m.positions(it, ts)
	cur := m.selPos(it, ts)
	i := 0
	for n, p := range ps {
		if p == cur {
			i = n
		}
	}
	switch {
	case !heads:
		i = min(max(i+delta, 0), len(ps)-1)
	case delta > 0:
		for j := i + 1; j < len(ps); j++ {
			if ps[j].head() {
				i = j
				break
			}
		}
	default:
		// Inside a comment, K goes to its header first.
		for j := i - 1; j >= 0; j-- {
			if ps[j].head() {
				i = j
				break
			}
		}
	}
	m.csel[it.ID] = selection{key: posKey(ts, ps[i]), idx: i}
}

// markRead tells the daemon the user saw the active PR's comments: any
// key pressed while its tab is active counts, as for the unseen mark.
func (m *Model) markRead() {
	it := m.current()
	if it == nil || !m.inPR || it.NewComments() == 0 || !m.connected || m.quit {
		return
	}
	last := it.LatestComment()
	if m.readSent[it.ID].Equal(last) {
		return
	}
	if m.readSent == nil {
		m.readSent = map[string]time.Time{}
	}
	m.readSent[it.ID] = last
	m.backend.Send(ipc.Command{Op: ipc.OpCommentsRead, ID: it.ID})
}

// commentsBody is the comment threads list of the current tab.
func (m *Model) commentsBody(w, rows int) []line {
	it := m.current()
	if it == nil {
		return nil
	}
	ts := m.threads(it)
	if len(ts) == 0 {
		if it.HeadSHA == "" {
			return nil
		}
		return []line{{{" no comments fetched yet", sSecondary}}}
	}
	readAt := m.readMark(it)
	groups := make([]int, len(ts))
	for i, t := range ts {
		groups[i] = threadGroup(t, readAt)
	}
	m.listW = w
	p := m.selPos(it, ts)
	names := threadNames(ts)
	expand := func(i int) ([]line, [][2]int) {
		if !m.isExpanded(it, ts[i]) {
			return nil, nil
		}
		sel := cpos{-1, -1, 0}
		if i == p.thread {
			sel = p
		}
		return m.commentLines(ts[i], w, readAt, sel)
	}
	// The thread row under the cursor stays in view with as much of its
	// comments as fits; a comment line under the cursor stays in view.
	from, to := 0, -1
	if p.comment >= 0 {
		_, spans := expand(p.thread)
		from = 1 + spans[p.comment][0] + p.line
		to = from
	}
	groupStyle := [...]string{sNew, sAccent, sSecondary}
	out, _, _ := m.groupedRows("c\x00"+it.ID, groups, p.thread, from, to, rows,
		func(g, n int) line {
			return line{{" " + threadGroupNames[g], groupStyle[g] + sBold}, {" · " + strconv.Itoa(n), sSecondary}}
		},
		func(i int) []line {
			lines, _ := expand(i)
			return append([]line{m.threadRow(it, ts[i], names[ts[i].ID], i == p.thread && p.comment < 0, w, readAt)}, lines...)
		})
	return out
}

// Comment list columns: marker, icon, thread, time, author.
const authorW = 16

// lastW fits the latest comment's age, e.g. "2d22h ago".
const lastW = 10

func threadNameWidth(w int) int { return max(w-3-1-authorW-1-lastW, 8) }

// threadRow renders one row of the comment list, w cells wide: the
// thread with its comment count and latest comment, how long ago and by
// whom it was written.
func (m *Model) threadRow(it *model.Item, t model.Thread, name string, selected bool, w int, readAt time.Time) line {
	nameW := threadNameWidth(w)
	marker, nameStyle := seg{" ", ""}, sText
	if selected {
		nameStyle = sBold + sStrong
		if !m.Color {
			marker = seg{"›", ""}
		}
	}
	ic := seg{commentMark(), sAccent}
	switch {
	case t.NewSince(readAt) > 0:
		ic = seg{unseenMark, sBold + sNew}
	case t.Resolved:
		ic = seg{model.Passed.Icon(), sSecondary}
	}
	cell := line{{" " + name, nameStyle}}
	if t.Outdated {
		cell = append(cell, seg{" outdated", sSecondary})
	}
	if it.WatchingThread(t.ID) {
		cell = append(cell, seg{" " + bellIcon, bellStyle(it, sCyan)})
	}
	// The count, then how many are new: always in this order and style.
	if t.Total > 0 {
		cell = append(cell, seg{" · " + strconv.Itoa(t.Total), sSecondary})
	}
	if n := t.NewSince(readAt); n > 0 {
		cell = append(cell, seg{" · " + strconv.Itoa(n) + " new", sNew})
	}
	when, author := "", ""
	if c := t.Last(); c != nil {
		when = human(m.now().Sub(c.CreatedAt)) + " ago"
		author = c.Author
		if body := c.Summary(); body != "" {
			cell = append(cell, seg{"  " + body, sSecondary})
		}
	} else {
		cell = append(cell, seg{"  no comments yet", sSecondary})
	}
	// The cell is cut a column short of the author, so a cut snippet's
	// "…" never touches the name.
	l := append(line{marker, ic}, fill(cell, nameW+1, "")...)
	l = append(l, seg{" " + padRight(author, authorW), sSecondary}, seg{" " + padLeft(when, lastW), sMuted})
	if selected && m.Color {
		return withStyle(fill(l, w, ""), bgSelect+sBold)
	}
	return l
}

// threadNames are the names the list shows for ts, by thread ID: a code
// thread is its file and line, with as many parent directories as it
// takes to tell files of the same name apart.
func threadNames(ts []model.Thread) map[string]string {
	names := map[string]string{}
	paths := map[string]bool{}
	for _, t := range ts {
		if t.Path != "" {
			paths[t.Path] = true
		}
	}
	suffix := func(path string, k int) string {
		parts := strings.Split(path, "/")
		return strings.Join(parts[max(len(parts)-k, 0):], "/")
	}
	for _, t := range ts {
		if t.Path == "" {
			names[t.ID] = t.Name()
			continue
		}
		k := 1
		for clash := true; clash && k < 32; k++ {
			clash = false
			for p := range paths {
				if p != t.Path && suffix(p, k) == suffix(t.Path, k) {
					clash = true
				}
			}
			if !clash {
				break
			}
		}
		name := suffix(t.Path, k)
		if t.Line > 0 {
			name += ":" + strconv.Itoa(t.Line)
		}
		names[t.ID] = name
	}
	return names
}

// toggleThread expands the selected thread to show each of its fetched
// comments in full, or folds it back to its latest; folding from one of
// its comments selects the thread.
func (m *Model) toggleThread() {
	it, t := m.selectedThread()
	if t == nil {
		return
	}
	if m.expanded == nil {
		m.expanded = map[string]bool{}
	}
	k := it.ID + "\x00" + t.ID
	if m.expanded[k] {
		delete(m.expanded, k)
		ts := m.threads(it)
		for i := range ts {
			if ts[i].ID == t.ID {
				m.selectThread(it, ts, i)
			}
		}
	} else {
		m.expanded[k] = true
	}
}

// commentLines are the lines of an expanded thread, oldest comment
// first: for each, a line with its author, age and review state, then its
// text, wrapped. New comments carry the new mark. When the cursor is in
// the thread (sel), its line is highlighted and the comment it belongs
// to gets an accent bar in the gutter: what enter, Y and r act on. spans
// gives each comment's first and last line.
func (m *Model) commentLines(t model.Thread, w int, readAt time.Time, sel cpos) (out []line, spans [][2]int) {
	gutter := seg{"   │", sBorder}
	if t.Path != "" { // the list shows the file; here is the whole path
		out = append(out, line{gutter, {"   " + t.Name(), sSecondary}})
	}
	for _, l := range codeLines(t, w-8) {
		out = append(out, append(line{gutter, {"   ", ""}}, l...))
	}
	if n := t.Total - len(t.Comments); n > 0 {
		out = append(out, line{gutter, {"   ⋯ " + plural(n, "earlier comment") + " on GitHub", sSecondary}})
	}
	for i, c := range t.Comments {
		start := len(out)
		g := gutter
		if i == sel.comment {
			g = seg{"   ┃", sAccent + sBold}
		}
		mark := seg{"   ", ""}
		if c.Counts() && c.CreatedAt.After(readAt) {
			mark = seg{" " + unseenMark + " ", sBold + sNew}
		}
		who := seg{c.Author, sText + sBold}
		if c.Mine {
			who.style = sMuted + sBold
		}
		head := line{g, mark, who, {" · " + human(m.now().Sub(c.CreatedAt)) + " ago", sSecondary}}
		if c.Review != "" && c.Review != "commented" {
			head = append(head, seg{" · " + strings.ReplaceAll(c.Review, "_", " "), sAccent})
		}
		lines := []line{head}
		for _, l := range wrap(c.Body, bodyWidth(w)) {
			lines = append(lines, line{g, {"     " + l, sText}})
		}
		if i == sel.comment && sel.line < len(lines) {
			cur := lines[sel.line]
			if m.Color {
				cur = withStyle(fill(cur, w, ""), bgSelect+sBold)
			} else {
				cur = append(line{{"   ›", ""}}, cur[1:]...)
			}
			lines[sel.line] = cur
		}
		out = append(out, lines...)
		spans = append(spans, [2]int{start, len(out) - 1})
	}
	return out, spans
}

// codeContext is how many lines before the commented ones are shown.
const codeContext = 3

// codeLines shows the code a review thread is about: the end of its diff
// hunk, the commented lines (in bold) with codeContext lines before them,
// colored like a diff and cut to w cells.
func codeLines(t model.Thread, w int) []line {
	if t.Hunk == "" {
		return nil
	}
	lines := strings.Split(t.Hunk, "\n")
	commented := 1
	if t.StartLine > 0 && t.StartLine < t.Line {
		commented = t.Line - t.StartLine + 1
	}
	from := max(len(lines)-commented-codeContext, 0)
	var out []line
	for i, l := range lines[from:] {
		l = strings.ReplaceAll(l, "\t", "    ")
		style := sMuted
		switch {
		case strings.HasPrefix(l, "@@"):
			style = sSecondary
		case strings.HasPrefix(l, "+"):
			style = sGreen
		case strings.HasPrefix(l, "-"):
			style = sRed
		}
		if from+i >= len(lines)-commented {
			style += sBold
		}
		out = append(out, line{{truncate(l, w), style}})
	}
	return out
}

// findThreads returns the current tab's comment threads (as displayed) and
// the indexes of those matching the find query, ignoring case, best
// first: the thread's name, or its latest comment's author or text.
func (m *Model) findThreads() ([]model.Thread, []int) {
	it := m.current()
	if it == nil {
		return nil, nil
	}
	ts := m.threads(it)
	q := strings.ToLower(string(m.input))
	type hit struct{ idx, score int }
	var hits []hit
	for i, t := range ts {
		text := t.Name()
		if c := t.Last(); c != nil {
			text += " " + c.Author + " " + c.Body
		}
		if s, ok := fuzzy(q, strings.ToLower(text)); ok {
			hits = append(hits, hit{i, s})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score < hits[b].score })
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = h.idx
	}
	return ts, out
}

// findThreadsBody lists the threads of the current tab that match the
// find query.
func (m *Model) findThreadsBody(w, rows int) []line {
	it := m.current()
	ts, matches := m.findThreads()
	if len(matches) == 0 {
		return []line{{{" no matching thread", sSecondary}}}
	}
	readAt := m.readMark(it)
	names := threadNames(ts)
	sel := min(m.findSel, len(matches)-1)
	m.findSel = sel
	out := []line{{{" " + strconv.Itoa(len(matches)) + " of " + strconv.Itoa(len(ts)) + " threads match", sSecondary}}}
	start := max(sel-(rows-1)+1, 0)
	for n, idx := range matches[start:] {
		if len(out) >= rows {
			break
		}
		out = append(out, m.threadRow(it, ts[idx], names[ts[idx].ID], start+n == sel, w, readAt))
	}
	return out
}

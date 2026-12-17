package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clobrano/ghwatch/internal/model"
)

// The PR list is the home screen: one row per watched PR, grouped by
// status, like jira-tabbed-tui's issue list. enter opens the selected PR's
// view, esc comes back.

// PR list groups, in display order: by the PR's own status, not its CI
// (each row shows that).
const (
	prOpen = iota
	prQueued
	prMerged
	prClosed
)

var prGroupNames = [...]string{"Open", "Queued", "Merged", "Closed"}

// prGroupStyle is a group header's style: the color of the PR state chip
// (OPEN, MERGED, CLOSED), blue for the merge queue. A function, as the
// styles are set by the theme at startup.
func prGroupStyle(g int) string {
	return [...]string{sGreen, sBlue, sMagenta, sRed}[g]
}

// prGroup puts a PR in its list group, by its status: open, waiting in
// the merge queue, merged or closed.
func prGroup(it model.Item) int {
	switch {
	case it.Lifecycle == model.LifeMerged:
		return prMerged
	case it.Lifecycle == model.LifeClosed:
		return prClosed
	case it.MergeQueue != nil:
		return prQueued
	}
	return prOpen
}

// prState is the state a PR's icon shows: pending until its first poll.
func prState(it model.Item) model.State {
	if it.HeadSHA == "" && it.Error == "" && it.Lifecycle == model.Open {
		return model.Pending
	}
	return model.ItemState(it)
}

// Sort fields of the PR list, in the sort picker's order. The first,
// watchlist order, is the default.
var sortFields = []struct{ id, label string }{
	{"", "watchlist order"},
	{"name", "name (repo#N)"},
	{"title", "title"},
	{"author", "author"},
}

// sortKey is what the list sorts it by, for a sort field: lower case, so
// the order ignores case; numbers by value.
func sortKey(it model.Item, field string, items []model.Item) string {
	switch field {
	case "name":
		// Pad the number, so #9 comes before #10.
		name := prName(it, items)
		if i := strings.LastIndexByte(name, '#'); i >= 0 {
			name = fmt.Sprintf("%s#%010s", name[:i], name[i+1:])
		}
		return strings.ToLower(name)
	case "title":
		return strings.ToLower(it.Title)
	case "author":
		return strings.ToLower(it.Author)
	}
	return ""
}

// order returns the indexes of the snapshot's items in list order: by
// group, then by the sort field (watchlist order by default), ties in
// watchlist order.
func (m *Model) order() []int {
	items := m.items()
	out := make([]int, len(items))
	for i := range out {
		out[i] = i
	}
	sort.SliceStable(out, func(a, b int) bool {
		ia, ib := items[out[a]], items[out[b]]
		if ga, gb := prGroup(ia), prGroup(ib); ga != gb {
			return ga < gb
		}
		if m.sortField == "" {
			if m.sortDesc {
				return out[a] > out[b]
			}
			return false
		}
		ka, kb := sortKey(ia, m.sortField, items), sortKey(ib, m.sortField, items)
		if m.sortDesc {
			return ka > kb
		}
		return ka < kb
	})
	return out
}

// sortLabel says how the list is sorted, for the footer: "" for the
// default, else e.g. "title ↑".
func (m *Model) sortLabel() string {
	if m.sortField == "" && !m.sortDesc {
		return ""
	}
	name := "watchlist"
	if m.sortField != "" {
		name = m.sortField
	}
	if m.sortDesc {
		return name + " ↓"
	}
	return name + " ↑"
}

// openSort opens the sort picker on the current sort field.
func (m *Model) openSort() {
	m.mode, m.sortSel = modeSort, 0
	for i, f := range sortFields {
		if f.id == m.sortField {
			m.sortSel = i
		}
	}
}

// keySort handles the sort picker: choosing the current field again flips
// the direction, like jira-tabbed-tui's.
func (m *Model) keySort(k string) {
	switch k {
	case "j", kDown, kTab:
		m.sortSel = (m.sortSel + 1) % len(sortFields)
	case "k", kUp, kShiftTab:
		m.sortSel = (m.sortSel - 1 + len(sortFields)) % len(sortFields)
	case kEnter, " ":
		f := sortFields[m.sortSel].id
		if f == m.sortField {
			m.sortDesc = !m.sortDesc
		} else {
			m.sortField, m.sortDesc = f, false
		}
		m.mode = modeNormal
	case kEsc, "q", "s":
		m.mode = modeNormal
	}
}

// sortContent is the sort picker panel.
func (m *Model) sortContent() []line {
	const rowW = 36
	out := []line{
		{{"Sort the PRs inside each group.", sMuted}},
		{{"The current order again flips its direction.", sMuted}},
		{},
	}
	for i, f := range sortFields {
		label := f.label
		if f.id == m.sortField {
			if m.sortDesc {
				label += "  ↓"
			} else {
				label += "  ↑"
			}
		}
		l := line{{"  ", ""}, {label, sText}}
		if i == m.sortSel {
			l = line{{"› ", sAccent + sBold}, {label, sBold + sStrong}}
			if m.Color {
				l = withStyle(fill(l, rowW, ""), bgSoft)
			}
		}
		out = append(out, l)
	}
	return append(out, line{}, line{{"j/k move · enter choose · esc close", sSecondary}})
}

// listPos is the selected PR's position in the list.
func (m *Model) listPos(order []int) int {
	for p, i := range order {
		if i == m.activeIdx {
			return p
		}
	}
	return 0
}

// stepPR moves the selection delta PRs along the list, stopping at its
// ends.
func (m *Model) stepPR(delta int) {
	order := m.order()
	if len(order) == 0 {
		return
	}
	p := min(max(m.listPos(order)+delta, 0), len(order)-1)
	m.setActive(order[p])
}

// stepPRGroup moves the selection to the first PR of the next group, or
// (delta < 0) to the first of its group, then of the previous one.
func (m *Model) stepPRGroup(delta int) {
	order := m.order()
	if len(order) == 0 {
		return
	}
	items := m.items()
	g := func(p int) int { return prGroup(items[order[p]]) }
	p := m.listPos(order)
	if delta > 0 {
		for q := p + 1; q < len(order); q++ {
			if g(q) != g(p) {
				m.setActive(order[q])
				return
			}
		}
		return
	}
	start := p
	for start > 0 && g(start-1) == g(p) {
		start--
	}
	if start == p && start > 0 {
		start--
		for start > 0 && g(start-1) == g(p-1) {
			start--
		}
	}
	m.setActive(order[start])
}

// openPR shows the selected PR's view.
func (m *Model) openPR() {
	if m.current() == nil {
		return
	}
	m.inPR = true
	m.pinnedID = "" // a visit starts: the order catches up with the bells
}

// prName is how the list names a PR: repo#N, with its owner only when
// another watched repository has the same name.
func prName(it model.Item, items []model.Item) string {
	if it.Number == 0 {
		return it.ID
	}
	owner, repo, ok := strings.Cut(it.Repo, "/")
	if !ok {
		return it.Repo + "#" + strconv.Itoa(it.Number)
	}
	for _, o := range items {
		if o.Repo != it.Repo && strings.HasSuffix(o.Repo, "/"+repo) {
			return owner + "/" + repo + "#" + strconv.Itoa(it.Number)
		}
	}
	return repo + "#" + strconv.Itoa(it.Number)
}

// ciCell is the CI column: an icon and a count for each of failing,
// running and passed checks; the queue position while queued; nothing
// once the PR is merged or closed.
func ciCell(it model.Item) line {
	switch {
	case it.Lifecycle != model.Open:
		return nil
	case it.MergeQueue != nil:
		q := model.Queued.Icon()
		if it.MergeQueue.Position > 0 {
			q += strconv.Itoa(it.MergeQueue.Position)
		}
		return line{{q, stateStyle(model.Queued)}}
	case it.HeadSHA == "":
		return line{{"…", sSecondary}}
	}
	n := map[model.State]int{}
	for _, c := range it.Checks {
		switch c.State {
		case model.Failed:
			n[model.Failed]++
		case model.Running, model.Pending:
			n[model.Running]++
		case model.Passed:
			n[model.Passed]++
		}
	}
	var out line
	for _, st := range []model.State{model.Failed, model.Running, model.Passed} {
		if n[st] == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, seg{" ", ""})
		}
		out = append(out, seg{st.Icon() + strconv.Itoa(n[st]), stateStyle(st)})
	}
	return out
}

// reviewCell is the review column: whether your review is requested, and
// the review you last left, one glyph each.
func reviewCell(r model.MyReview) line {
	var out line
	if r.Requested {
		out = append(out, seg{"?", sNew + sBold})
	}
	switch r.State {
	case "approved":
		out = append(out, seg{model.Passed.Icon(), sGreen})
	case "changes_requested":
		out = append(out, seg{model.Failed.Icon(), sRed})
	case "commented":
		out = append(out, seg{commentMark(), sMuted})
	case "pending":
		out = append(out, seg{model.Pending.Icon(), sYellow})
	case "dismissed":
		out = append(out, seg{model.Skipped.Icon(), sMuted})
	}
	return out
}

// lastActivity is when a PR last moved: its latest push or comment.
func lastActivity(it model.Item) time.Time {
	t := it.PushedAt
	if c := it.LatestComment(); c.After(t) {
		t = c
	}
	return t
}

// age is a compact age: now, 5m, 3h, 2d.
func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(max(int(d.Minutes()), 0)) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours())/24) + "d"
}

// listCols are the PR list's column widths. A zero width hides the
// column: on a narrow screen Last goes first, then Rev, then Author, then
// new comments.
type listCols struct{ pr, title, author, ci, rev, com, last int }

// listAuthorW caps the PR list's Author column; longer logins are cut.
const listAuthorW = 16

const (
	gutterW = 4 // selection marker, unseen mark, state icon, space
	colGap  = 2
)

func (m *Model) listColumns(w int) listCols {
	items := m.items()
	c := listCols{pr: 2, author: 6, ci: 2, rev: 3, com: 3, last: 4}
	for _, it := range items {
		pw := strWidth(prName(it, items))
		if it.HasAlerts() {
			pw += 2
		}
		c.pr = max(c.pr, pw)
		c.author = max(c.author, strWidth(it.Author))
		c.ci = max(c.ci, ciCell(it).width())
		c.rev = max(c.rev, reviewCell(it.Review).width())
	}
	c.pr, c.ci, c.author = min(c.pr, 32), min(c.ci, 16), min(c.author, listAuthorW)
	used := func() int {
		n := gutterW + c.pr + colGap + colGap + c.ci
		for _, x := range []int{c.author, c.rev, c.com, c.last} {
			if x > 0 {
				n += colGap + x
			}
		}
		return n
	}
	for _, drop := range []*int{&c.last, &c.rev, &c.author, &c.com} {
		if w-used() >= 20 {
			break
		}
		*drop = 0
	}
	c.title = max(w-used(), 8)
	return c
}

// listHeader is the PR list's column header.
func (m *Model) listHeader(w int) line {
	c := m.listColumns(w)
	l := line{{strings.Repeat(" ", gutterW) + padRight("PR", c.pr) + "  " + padRight("Title", c.title), sBold + sText}}
	if c.author > 0 {
		l = append(l, seg{"  " + padRight("Author", c.author), sBold + sText})
	}
	l = append(l, seg{"  " + padRight("CI", c.ci), sBold + sText})
	if c.rev > 0 {
		l = append(l, seg{"  " + padRight("Rev", c.rev), sBold + sText})
	}
	if c.com > 0 {
		l = append(l, seg{"  " + padLeft(commentMark(), c.com), sBold + sText})
	}
	if c.last > 0 {
		l = append(l, seg{"  " + padLeft("Last", c.last), sBold + sText})
	}
	return l
}

// prRow is one PR of the list.
func (m *Model) prRow(it *model.Item, selected bool, c listCols) line {
	marker := seg{" ", ""}
	if selected {
		marker = seg{"›", sAccent + sBold}
	}
	unseen := seg{" ", ""}
	if it.Unseen {
		unseen = seg{unseenMark, sNew + sBold}
	}
	st := prState(*it)
	l := line{marker, unseen, icon(st), {" ", ""}}
	name := line{{prName(*it, m.items()), sText + sBold}}
	if it.HasAlerts() {
		name = append(name, seg{" " + bellIcon, bellStyle(it, sCyan)})
	}
	l = append(l, fill(name, c.pr, "")...)
	title := it.Title
	if title == "" {
		title = it.Error
	}
	l = append(l, seg{"  ", ""}, seg{padRight(truncate(title, c.title), c.title), sText})
	if c.author > 0 {
		l = append(l, seg{"  " + padRight(it.Author, c.author), sSecondary})
	}
	l = append(l, seg{"  ", ""})
	l = append(l, fill(ciCell(*it), c.ci, "")...)
	if c.rev > 0 {
		l = append(l, seg{"  ", ""})
		l = append(l, fill(reviewCell(it.Review), c.rev, "")...)
	}
	if c.com > 0 {
		cell := ""
		if n := it.NewComments(); n > 0 {
			cell = strconv.Itoa(n)
		}
		l = append(l, seg{"  " + padLeft(cell, c.com), sNew + sBold})
	}
	if c.last > 0 {
		cell := ""
		if t := lastActivity(*it); !t.IsZero() {
			cell = age(m.now().Sub(t))
		}
		l = append(l, seg{"  " + padLeft(cell, c.last), sSecondary})
	}
	if selected && m.Color {
		return withStyle(l, bgSelect+sBold)
	}
	return l
}

// listBody is the PR list: a header row per group, then its PRs.
func (m *Model) listBody(w, rows int) []line {
	items := m.items()
	if len(items) == 0 {
		return []line{
			{{" Nothing watched yet", sBold}},
			{{" press a to add a PR, or run: ghwatch add <PR URL>", sSecondary}},
		}
	}
	order := m.order()
	sel := m.listPos(order)
	groups := make([]int, len(order))
	for p, i := range order {
		groups[p] = prGroup(items[i])
	}
	c := m.listColumns(w)
	out, _, _ := m.groupedRows("\x00list", groups, sel, 0, -1, rows,
		func(g, n int) line {
			return line{{" " + prGroupNames[g], prGroupStyle(g) + sBold}, {" · " + strconv.Itoa(n), sSecondary}}
		},
		func(p int) []line {
			return []line{fill(m.prRow(&items[order[p]], p == sel, c), w, "")}
		})
	return out
}

// positionLine says where the selection is in the list, like
// jira-tabbed-tui: "PR 3 of 12".
func (m *Model) positionLine() line {
	n := len(m.items())
	if n == 0 {
		return line{}
	}
	return line{{fmt.Sprintf("   PR %d of %d", m.listPos(m.order())+1, n), sSecondary}}
}

// breadcrumb is the line under the title bar: "PRs" on the list, "PRs ›
// org/repo#N" in a PR's view, with its place in the list.
func (m *Model) breadcrumb(w int) line {
	left := line{{" PRs", sBold + sAccent}}
	it := m.current()
	if !m.inPR || it == nil {
		return left
	}
	left = append(left, seg{" › ", sDim}, seg{ref(*it), sBold + sStrong})
	order := m.order()
	right := line{{fmt.Sprintf("%d of %d", m.listPos(order)+1, len(order)), sSecondary}, {" · ", sDim},
		{"esc", sBold + sAccent}, {" list ", sSecondary}}
	return spread(left, right, w)
}

// findPRs returns the list order and the positions of the PRs matching
// the find query, by name, title, author or branch, best first.
func (m *Model) findPRs() ([]int, []int) {
	items := m.items()
	order := m.order()
	q := strings.ToLower(string(m.input))
	type hit struct{ pos, score int }
	var hits []hit
	for p, i := range order {
		it := items[i]
		text := strings.ToLower(strings.Join([]string{prName(it, items), it.Title, it.Author, it.Branch}, " "))
		if s, ok := fuzzy(q, text); ok {
			hits = append(hits, hit{p, s})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score < hits[b].score })
	out := make([]int, len(hits))
	for n, h := range hits {
		out[n] = h.pos
	}
	return order, out
}

// findPRsBody lists the PRs matching the find query.
func (m *Model) findPRsBody(w, rows int) []line {
	order, matches := m.findPRs()
	if len(matches) == 0 {
		return []line{{{" no matching PR", sSecondary}}}
	}
	items := m.items()
	sel := min(m.findSel, len(matches)-1)
	m.findSel = sel
	c := m.listColumns(w)
	out := []line{{{fmt.Sprintf(" %d of %d PRs match", len(matches), len(order)), sSecondary}}}
	start := max(sel-(rows-1)+1, 0)
	for n, p := range matches[start:] {
		if len(out) >= rows {
			break
		}
		out = append(out, fill(m.prRow(&items[order[p]], start+n == sel, c), w, ""))
	}
	return out
}

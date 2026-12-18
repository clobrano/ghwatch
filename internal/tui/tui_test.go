package tui

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/clobrano/ghwatch/internal/config"
	"github.com/clobrano/ghwatch/internal/ipc"
	"github.com/clobrano/ghwatch/internal/model"
)

type fakeBackend struct {
	sent   []ipc.Command
	opened []string
	copied []string
	// edits are the texts the fake editor returns, in turn; edited
	// records the texts it was given.
	edits  []string
	edited []string
}

func (f *fakeBackend) Edit(text string) (string, error) {
	f.edited = append(f.edited, text)
	if len(f.edits) == 0 {
		return text, errors.New("no editor")
	}
	out := f.edits[0]
	f.edits = f.edits[1:]
	return out, nil
}

func (f *fakeBackend) Send(c ipc.Command)  { f.sent = append(f.sent, c) }
func (f *fakeBackend) Open(u string) error { f.opened = append(f.opened, u); return nil }
func (f *fakeBackend) Copy(s string) error { f.copied = append(f.copied, s); return nil }

var now = time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) *time.Time { t := now.Add(-d); return &t }

func snapshot() *model.Snapshot {
	items := []model.Item{
		{ID: "pr:org/repo#123", Repo: "org/repo", Number: 123, Title: "Fix lease renewal race", Author: "jdoe",
			Branch: "fix-lease-race", HeadSHA: "a1b2c3d4e5", PushedAt: now.Add(-52 * time.Minute), Lifecycle: model.Open,
			URL: "https://github.com/org/repo/pull/123", Alerts: true,
			Checks: []model.Check{
				{Name: "lint", Source: "Actions", State: model.Passed, StartedAt: at(10 * time.Minute), CompletedAt: at(8 * time.Minute), URL: "u/lint", Required: true},
				{Name: "e2e-aws-ovn", Source: "Prow", State: model.Failed, URL: "u/e2e", Required: true},
				{Name: "e2e-metal-ipi", Source: "Prow", State: model.Running, StartedAt: at(23 * time.Minute), URL: "u/metal"},
				{Name: "tide", Source: "Prow", State: model.Pending},
			}},
		{ID: "pr:org/repo#131", Repo: "org/repo", Number: 131, Title: "SBD timeout", Branch: "sbd-timeout", HeadSHA: "b", Lifecycle: model.Open,
			Checks: []model.Check{{Name: "unit", Source: "Actions", State: model.Running}}},
		{ID: "pr:acme/infra#58", Repo: "acme/infra", Number: 58, Title: "Docs", HeadSHA: "c", Lifecycle: model.LifeMerged},
	}
	for i := range items {
		items[i].State = model.ItemState(items[i])
	}
	return &model.Snapshot{Schema: 1, Items: items, Settings: model.DefaultSettings()}
}

func newModel() (*Model, *fakeBackend) {
	be := &fakeBackend{}
	m := NewModel(be)
	m.view = viewChecks // most tests are about the checks list
	m.now = func() time.Time { return now }
	m.Color = false
	m.SetConnected(true)
	m.SetSnapshot(snapshot())
	m.inPR = true // most tests are about a PR's view; the list's set it off
	return m, be
}

// prListRow renders the PR list and returns the row of the PR named name
// (repo#N), or "".
func prListRow(m *Model, name string) string {
	in := m.inPR
	m.inPR = false
	defer func() { m.inPR = in }()
	for _, r := range m.View(100, 16) {
		if strings.Contains(r, " "+name+" ") {
			return r
		}
	}
	return ""
}

func keys(m *Model, ks ...string) {
	for _, k := range ks {
		m.Key(k)
	}
}

func TestView(t *testing.T) {
	m, _ := newModel()
	screen := strings.Join(m.View(90, 16), "\n")
	for _, want := range []string{
		" PRs › org/repo#123",
		"1 of 3 · esc list",
		"[OPEN] Fix lease renewal race  org/repo#123",
		"@jdoe",
		" CI:       2/4 done · 1 failing, all required · 2 running · on a1b2c3d, pushed 52m ago",
		" alerts:   on for the PR",
		"running 23m",
		"pending",
		" opt",
		"connected",
	} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	rows := m.View(90, 18)
	if len(rows) != 18 {
		t.Errorf("View returned %d rows", len(rows))
	}
	// Failed first, then running (and pending), then passed, each under a
	// header; the first failure is selected.
	want := []string{" Failed · 1", "›× e2e-aws-ovn", " Running · 2", " * e2e-metal-ipi", " o tide", " Passed · 1", " √ lint"}
	body := listRows(rows)
	for i, prefix := range want {
		if i >= len(body) || !strings.HasPrefix(body[i], prefix) {
			t.Errorf("list row %d: want prefix %q in\n%s", i, prefix, strings.Join(body, "\n"))
		}
	}
	top := boxTop(rows)
	if top < 0 || !strings.Contains(rows[top+1], "Check") || !strings.Contains(rows[top+1], "Time") || !strings.Contains(rows[top+1], "Source") {
		t.Errorf("box top at %d:\n%s", top, strings.Join(rows, "\n"))
	}
	// The box ends after its last row; the footer stays at the bottom.
	if !strings.HasPrefix(rows[top+2+len(want)], "└") || !strings.Contains(rows[17], "connected") {
		t.Errorf("box or footer misplaced:\n%s", strings.Join(rows, "\n"))
	}
	if len(body) > 6 && !strings.Contains(body[6], "2m") {
		t.Errorf("lint row lacks its duration: %q", body[6])
	}
}

func TestNavigationAndActions(t *testing.T) {
	m, be := newModel()
	keys(m, "j", kEnter, "o", "Y", "y")
	if !reflect.DeepEqual(be.opened, []string{"u/metal", "https://github.com/org/repo/pull/123"}) {
		t.Errorf("opened = %v", be.opened)
	}
	if !reflect.DeepEqual(be.copied, []string{"u/metal", "https://github.com/org/repo/pull/123"}) {
		t.Errorf("copied = %v", be.copied)
	}
	keys(m, "G")
	if _, c := m.selected(); c.Name != "lint" {
		t.Errorf("G selected %s", c.Name)
	}
	keys(m, "g", "g")
	if _, c := m.selected(); c.Name != "e2e-aws-ovn" {
		t.Errorf("gg selected %s", c.Name)
	}
	keys(m, "l")
	if m.active != "pr:org/repo#131" {
		t.Errorf("l: active = %s", m.active)
	}
	keys(m, "g", "t", "g", "t") // stops at the end of the list
	if m.active != "pr:acme/infra#58" {
		t.Errorf("gt: active = %s", m.active)
	}
	keys(m, "g", "T", "g", "T", "g", "T")
	if m.active != "pr:org/repo#123" {
		t.Errorf("gT: active = %s", m.active)
	}

	// Selection is remembered per PR.
	keys(m, "j", "l", "h")
	if _, c := m.selected(); c.Name != "e2e-metal-ipi" {
		t.Errorf("selection not kept per tab: %s", c.Name)
	}

	keys(m, "n")
	if len(be.sent) != 1 || be.sent[0].Op != ipc.OpAlerts || *be.sent[0].On != false {
		t.Errorf("n sent %+v", be.sent)
	}
	keys(m, "p")
	if be.sent[1].Op != ipc.OpPoll {
		t.Errorf("p sent %+v", be.sent[1])
	}
	keys(m, "d", "n")
	if len(be.sent) != 2 {
		t.Errorf("declined unwatch was sent")
	}
	keys(m, "d", "y")
	if be.sent[2].Op != ipc.OpUnwatch || be.sent[2].ID != "pr:org/repo#123" {
		t.Errorf("d y sent %+v", be.sent[2])
	}
	keys(m, "R", "y")
	if be.sent[3].Op != ipc.OpRetest {
		t.Errorf("R y sent %+v", be.sent[3])
	}
	keys(m, "a", "o", "/", "r", "#", "9", kBackspace, "7", kEnter)
	if be.sent[4].Op != ipc.OpAdd || be.sent[4].ID != "o/r#7" {
		t.Errorf("add sent %+v", be.sent[4])
	}
	keys(m, "q")
	if !m.Quit() {
		t.Error("q did not quit")
	}
}

func TestUnwatchedPRKeepsPosition(t *testing.T) {
	m, _ := newModel()
	keys(m, "l")
	s := snapshot()
	s.Items = append(s.Items[:1], s.Items[2:]...)
	m.SetSnapshot(s)
	// The PR shown is gone: back to the list, on the PR that took its place.
	if m.active != "pr:acme/infra#58" || m.inPR {
		t.Errorf("active after removal = %s, in a PR %v", m.active, m.inPR)
	}
	m.SetSnapshot(&model.Snapshot{})
	if strings.Contains(strings.Join(m.View(80, 10), "\n"), "panic") || m.current() != nil {
		t.Error("empty snapshot not handled")
	}
}

func TestFind(t *testing.T) {
	m, be := newModel()
	// Searches the jobs of the current tab, ignoring case; tabs stay put.
	keys(m, "/", "M", "E", "T", "A", "L")
	rows := m.View(90, 16)
	if body := listRows(rows); !strings.Contains(body[0], "1 of 4 jobs match") || !strings.HasPrefix(body[1], "›* e2e-metal-ipi") {
		t.Errorf("find list =\n%s", strings.Join(body, "\n"))
	}
	if !strings.Contains(rows[15], "/METAL") {
		t.Errorf("footer = %q", rows[15])
	}
	keys(m, kEnter)
	if m.mode != modeNormal || m.active != "pr:org/repo#123" {
		t.Fatalf("mode %v, active %s", m.mode, m.active)
	}
	if _, c := m.selected(); c.Name != "e2e-metal-ipi" {
		t.Errorf("selected %s", c.Name)
	}
	keys(m, kEnter) // enter again opens the job
	if len(be.opened) != 1 || be.opened[0] != "u/metal" {
		t.Errorf("opened %v", be.opened)
	}

	// Several matches: substring matches first, arrows choose.
	keys(m, "/", "e", "2", "e")
	if _, matches := m.findMatches(); len(matches) != 2 {
		t.Fatalf("e2e matches %d jobs", len(matches))
	}
	keys(m, kDown, kEnter)
	if _, c := m.selected(); c.Name != "e2e-metal-ipi" {
		t.Errorf("second e2e match: selected %s", c.Name)
	}

	// No match, or esc: the selection does not move.
	keys(m, "/", "z", "z", "z")
	if !strings.Contains(strings.Join(m.View(90, 16), "\n"), "no matching job") {
		t.Error("no-match message missing")
	}
	keys(m, kEnter, "/", "l", "i", "n", "t", kEsc)
	if _, c := m.selected(); c.Name != "e2e-metal-ipi" {
		t.Errorf("selection moved to %s", c.Name)
	}

	// Jobs of another tab are not searched.
	keys(m, "/", "u", "n", "i", "t", kEnter)
	if m.active != "pr:org/repo#123" {
		t.Errorf("find switched tab to %s", m.active)
	}
}

func TestEventsPanel(t *testing.T) {
	m, be := newModel()
	keys(m, "N")
	screen := strings.Join(m.View(80, 20), "\n")
	if !strings.Contains(screen, "› [x] check failed") || !strings.Contains(screen, "[ ] global mute") {
		t.Errorf("events panel:\n%s", screen)
	}
	keys(m, " ", "k", kEnter, kEsc)
	if len(be.sent) != 2 || be.sent[0].Events[model.EventCheckFailed] != false || be.sent[1].Op != ipc.OpMute || !*be.sent[1].On {
		t.Errorf("sent %+v", be.sent)
	}
	if m.mode != modeNormal {
		t.Error("esc did not close the panel")
	}
}

func TestDisconnected(t *testing.T) {
	m, be := newModel()
	m.SetConnected(false)
	keys(m, "p")
	if len(be.sent) != 0 {
		t.Error("command sent while disconnected")
	}
	footer := m.View(100, 10)[9]
	if !strings.Contains(footer, "disconnected · stale") {
		t.Errorf("footer = %q", footer)
	}
}

func TestParseKeys(t *testing.T) {
	got := parseKeys([]byte("jk\x1b[A\x1b[B\r\x7f\x1b\x03é\x1b[Z\x1b[5~"))
	want := []string{"j", "k", kUp, kDown, kEnter, kBackspace, kEsc, kCtrlC, "é", kShiftTab, kPgUp}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseKeys = %q, want %q", got, want)
	}
	if got := parseKeys([]byte("\x1b")); !reflect.DeepEqual(got, []string{kEsc}) {
		t.Errorf("lone esc = %q", got)
	}
}

func TestTextHelpers(t *testing.T) {
	if got := truncate("e2e-metal-ipi", 6); got != "e2e-m…" {
		t.Errorf("truncate = %q", got)
	}
	if got := padLeft("2m", 5); got != "   2m" {
		t.Errorf("padLeft = %q", got)
	}
	for d, want := range map[time.Duration]string{41 * time.Second: "41s", 23 * time.Minute: "23m", 65 * time.Minute: "1h05m", 50 * time.Hour: "2d2h"} {
		if got := human(d); got != want {
			t.Errorf("human(%s) = %s, want %s", d, got, want)
		}
	}
}

func TestHelpFitsInColumns(t *testing.T) {
	// Tall enough: one column, every key and description.
	m, _ := newModel()
	keys(m, "?")
	screen := strings.Join(m.View(120, 40), "\n")
	if !strings.Contains(screen, "[Keybindings]") {
		t.Errorf("no title chip:\n%s", screen)
	}
	for _, sec := range helpSections {
		if !strings.Contains(screen, sec.title) {
			t.Errorf("help lacks section %q", sec.title)
		}
		for _, r := range sec.keys {
			if !strings.Contains(screen, r.desc) {
				t.Errorf("help lacks %q:\n%s", r.desc, screen)
			}
		}
	}
	// Short screen: the sections flow into columns and still all show.
	screen = strings.Join(m.View(200, 20), "\n")
	for _, sec := range helpSections {
		if !strings.Contains(screen, sec.title) {
			t.Errorf("short screen lacks section %q:\n%s", sec.title, screen)
		}
	}
	keys(m, "x")
	if m.mode != modeNormal {
		t.Error("any key should close help")
	}
}

func TestSelectionFollowsCheckAcrossGroups(t *testing.T) {
	m, _ := newModel()
	keys(m, "j") // e2e-metal-ipi, running
	s := snapshot()
	s.Items[0].Checks[2].State = model.Failed
	m.SetSnapshot(s)
	if _, c := m.selected(); c.Name != "e2e-metal-ipi" {
		t.Fatalf("selection moved to %s", c.Name)
	}
	rows := m.View(90, 16)
	if body := listRows(rows); !strings.HasPrefix(body[0], " Failed · 2") || !strings.HasPrefix(body[2], "›× e2e-metal-ipi") {
		t.Errorf("rows =\n%s", strings.Join(body, "\n"))
	}

	// On a new head the check is gone: the selection keeps its position.
	s = snapshot()
	s.Items[0].HeadSHA = "new"
	s.Items[0].Checks = []model.Check{{Name: "unit", Source: "Actions", State: model.Pending}, {Name: "lint", Source: "Actions", State: model.Pending}}
	m.SetSnapshot(s)
	if _, c := m.selected(); c.Name != "lint" {
		t.Errorf("after new head selected %s, want the check at the same position", c.Name)
	}
}

func TestGroupScrollShowsHeader(t *testing.T) {
	m, _ := newModel()
	// 5 list rows for 7 entries: the passed group starts below the fold.
	rows := m.View(90, 16)
	if body := listRows(rows); len(body) != 5 || strings.Contains(strings.Join(body, "\n"), "lint") {
		t.Fatalf("want 5 rows without lint:\n%s", strings.Join(body, "\n"))
	}
	keys(m, "G")
	body := strings.Join(listRows(m.View(90, 16)), "\n")
	if !strings.Contains(body, "Passed · 1") || !strings.Contains(body, "›√ lint") {
		t.Errorf("body =\n%s", body)
	}
	keys(m, "g", "g")
	if first := listRows(m.View(90, 16))[0]; !strings.HasPrefix(first, " Failed · 1") {
		t.Errorf("scrolled back, first body row = %q", first)
	}
}

func TestCancelledGroupAtBottom(t *testing.T) {
	m, _ := newModel()
	s := snapshot()
	s.Items[0].Checks = append([]model.Check{{Name: "stale-job", Source: "Prow", State: model.Cancelled}}, s.Items[0].Checks...)
	m.SetSnapshot(s)
	rows := m.View(90, 20)
	want := []string{" Failed · 1", "›× e2e-aws-ovn", " Running · 2", " * e2e-metal-ipi", " o tide", " Passed · 1", " √ lint", " Cancelled · 1", " ø stale-job"}
	body := listRows(rows)
	for i, prefix := range want {
		if i >= len(body) || !strings.HasPrefix(body[i], prefix) {
			t.Errorf("list row %d: want prefix %q in\n%s", i, prefix, strings.Join(body, "\n"))
		}
	}
}

func TestBelledJobsFirstInGroup(t *testing.T) {
	m, _ := newModel()
	keys(m, "j", "j") // tide, the second running job
	order := func() []string {
		var names []string
		for _, r := range listRows(m.View(90, 20)) {
			if f := strings.Fields(r); len(f) > 1 && !strings.Contains(r, "·") {
				names = append(names, f[1])
			}
		}
		return names
	}

	// Ringing a bell does not move the job under the cursor...
	s := snapshot()
	s.Items[0].WatchedChecks = []string{"tide"}
	m.SetSnapshot(s)
	if got := strings.Join(order(), " "); got != "e2e-aws-ovn e2e-metal-ipi tide lint" {
		t.Errorf("after the bell, order = %s", got)
	}
	// ...the order catches up when the tab is opened again.
	keys(m, "l", "h")
	if got := strings.Join(order(), " "); got != "e2e-aws-ovn tide e2e-metal-ipi lint" {
		t.Errorf("back on the tab, order = %s", got)
	}
	if _, c := m.selected(); c.Name != "tide" {
		t.Errorf("selection moved to %s", c.Name)
	}

	// Silencing it does not move it either.
	m.SetSnapshot(snapshot())
	if got := strings.Join(order(), " "); got != "e2e-aws-ovn tide e2e-metal-ipi lint" {
		t.Errorf("after silencing, order = %s", got)
	}
	keys(m, "l", "h")
	if got := strings.Join(order(), " "); got != "e2e-aws-ovn e2e-metal-ipi tide lint" {
		t.Errorf("silenced, back on the tab, order = %s", got)
	}
}

func TestJobBell(t *testing.T) {
	m, be := newModel()
	keys(m, "j", "b") // e2e-metal-ipi
	if len(be.sent) != 1 || be.sent[0].Op != ipc.OpCheckAlerts || be.sent[0].Check != "e2e-metal-ipi" || !*be.sent[0].On {
		t.Fatalf("b sent %+v", be.sent)
	}

	// Once the daemon confirms, the job shows a bell, as does its tab even
	// with PR alerts off.
	s := snapshot()
	s.Items[0].Alerts = false
	s.Items[0].WatchedChecks = []string{"e2e-metal-ipi"}
	m.SetSnapshot(s)
	rows := m.View(90, 16)
	body := listRows(rows)
	if !strings.HasPrefix(body[3], "›* e2e-metal-ipi "+bellIcon+" ") || !strings.Contains(body[3], "running 23m") {
		t.Errorf("watched job row = %q", body[3])
	}
	if strings.Contains(body[1], bellIcon) {
		t.Errorf("unwatched job has a bell: %q", body[1])
	}
	if r, a := prListRow(m, "repo#123"), headerRow(rows, "alerts"); !strings.Contains(r, "repo#123 "+bellIcon) || a != " alerts:   "+bellIcon+" 1 job" {
		t.Errorf("list row = %q, alerts row = %q", r, a)
	}
	keys(m, "b")
	if !*be.sent[0].On || *be.sent[1].On {
		t.Errorf("second b should turn the bell off: %+v", be.sent[1])
	}
}

func TestMutePR(t *testing.T) {
	m, be := newModel()
	s := snapshot()
	s.Items[0].Alerts = false
	m.SetSnapshot(s)
	keys(m, "m")
	if len(be.sent) != 0 || !strings.Contains(m.View(90, 16)[15], "no alerts to mute") {
		t.Fatalf("m without alerts sent %+v, footer %q", be.sent, m.View(90, 16)[15])
	}

	s = snapshot()
	s.Items[0].Alerts = true
	s.Items[0].WatchedChecks = []string{"e2e-metal-ipi"}
	m.SetSnapshot(s)
	keys(m, "m")
	if len(be.sent) != 1 || be.sent[0].Op != ipc.OpMuteItem || be.sent[0].ID != s.Items[0].ID || !*be.sent[0].On {
		t.Fatalf("m sent %+v", be.sent)
	}

	// Muted, the PR keeps its alerts and bells, and says so.
	s.Items[0].Muted = true
	m.SetSnapshot(s)
	rows := m.View(90, 16)
	if a := headerRow(rows, "alerts"); a != " alerts:   "+bellIcon+" muted (m restores)" {
		t.Errorf("alerts row = %q", a)
	}
	if r := prListRow(m, "repo#123"); !strings.Contains(r, "repo#123 "+bellIcon) {
		t.Errorf("list row = %q", r)
	}
	if strings.Contains(rows[0], bellIcon) {
		t.Errorf("title bar counts a muted PR: %q", rows[0])
	}
	keys(m, "m")
	if *be.sent[1].On {
		t.Errorf("second m should restore: %+v", be.sent[1])
	}
}

func TestClearAlerts(t *testing.T) {
	m, be := newModel()
	s := snapshot()
	s.Items[0].Alerts = false
	m.SetSnapshot(s)
	keys(m, "c")
	if m.mode != modeNormal || !strings.Contains(m.View(90, 16)[15], "no alerts set") {
		t.Fatalf("c without alerts: mode %v, footer %q", m.mode, m.View(90, 16)[15])
	}

	s.Items[0].WatchedChecks = []string{"e2e-metal-ipi"}
	m.SetSnapshot(s)
	keys(m, "c", "n")
	if len(be.sent) != 0 {
		t.Errorf("declined clear was sent: %+v", be.sent)
	}
	keys(m, "c", "y")
	if len(be.sent) != 1 || be.sent[0].Op != ipc.OpClearAlerts || be.sent[0].ID != s.Items[0].ID {
		t.Errorf("c y sent %+v", be.sent)
	}
}

func TestOpenShowsFeedback(t *testing.T) {
	m, be := newModel()
	keys(m, kEnter)
	if len(be.opened) != 1 || be.opened[0] != "u/e2e" {
		t.Fatalf("opened %v", be.opened)
	}
	if !strings.Contains(m.View(90, 16)[15], "opening u/e2e") {
		t.Errorf("footer = %q", m.View(90, 16)[15])
	}
	m.Result("", errors.New("xdg-open: exit status 4"))
	if !strings.Contains(m.View(90, 16)[15], "xdg-open: exit status 4") {
		t.Errorf("browser failure not shown: %q", m.View(90, 16)[15])
	}
}

func TestTitleBar(t *testing.T) {
	m := NewModel(&fakeBackend{})
	m.now = func() time.Time { return now }
	m.Color = false
	if got := m.View(80, 10)[0]; !strings.HasPrefix(got, " GHWATCH  GitHub PR watcher") || !strings.Contains(got, "waiting for the daemon") {
		t.Errorf("before any state: %q", got)
	}

	m, _ = listModel() // on the list, the title bar sums up every PR
	s := snapshot()
	s.Items[1].WatchedChecks = []string{"unit"}
	s.PolledAt = now.Add(-42 * time.Second)
	m.SetSnapshot(s)
	got := m.View(100, 16)[0]
	for _, want := range []string{" GHWATCH  GitHub PR watcher · 3 PRs: 1 failing · 1 running · 1 merged", "polled 42s ago "} {
		if !strings.Contains(got, want) {
			t.Errorf("title = %q, lacks %q", got, want)
		}
	}
	if strings.Contains(got, "muted") {
		t.Errorf("title shows muted: %q", got)
	}

	s.Settings.Mute = true
	s.Stale = true
	s.Items = s.Items[:1]
	m.SetSnapshot(s)
	got = m.View(100, 16)[0]
	for _, want := range []string{"watcher · 1 PR: 1 failing · muted", "last poll 42s ago "} {
		if !strings.Contains(got, want) {
			t.Errorf("title = %q, lacks %q", got, want)
		}
	}

	s.PolledAt = time.Time{}
	m.SetSnapshot(s)
	if got := m.View(100, 16)[0]; !strings.Contains(got, "not polled yet") {
		t.Errorf("title = %q", got)
	}

	// In a PR's view, it sums up the other PRs: the PR shown has its own
	// header.
	m.inPR = true
	if got := m.View(100, 16)[0]; !strings.Contains(got, "watcher · no other PRs · muted") {
		t.Errorf("title in the only PR = %q", got)
	}
	s = snapshot()
	s.Items[1].Unseen = true
	m.SetSnapshot(withComments(s)) // #123 has 2 new comments, #131 changed
	got = m.View(120, 16)[0]
	for _, want := range []string{"watcher · 2 other PRs: 1 running · 1 merged  │  1 changed"} {
		if !strings.Contains(got, want) || strings.Contains(got, "failing") || strings.Contains(got, "new comment") {
			t.Errorf("title in #123 = %q, want %q and nothing of #123's", got, want)
		}
	}
	keys(m, "l") // in #131: #123's failure and comments are the others' now
	got = m.View(120, 16)[0]
	if !strings.Contains(got, "2 other PRs: 1 failing · 1 merged  │  2 new comments") || strings.Contains(got, "changed") {
		t.Errorf("title in #131 = %q", got)
	}
}

func TestMergeQueue(t *testing.T) {
	m, _ := newModel()
	s := snapshot()
	s.Items[1].MergeQueue = &model.MergeQueue{State: "awaiting_checks", Position: 2, EnqueuedAt: now.Add(-12 * time.Minute), ETASeconds: 480}
	s.Items[1].Checks[0].State = model.Passed
	m.SetSnapshot(s)
	keys(m, "l")
	rows := m.View(130, 16)
	if !strings.Contains(rows[0], "2 other PRs: 1 failing · 1 merged") {
		t.Errorf("title = %q", rows[0])
	}
	m.inPR = false
	if got := m.View(130, 16)[0]; !strings.Contains(got, "3 PRs: 1 failing · 1 queued · 1 merged") {
		t.Errorf("list title = %q", got)
	}
	m.inPR = true
	if r := prListRow(m, "repo#131"); !strings.Contains(r, "Q repo#131") || !strings.Contains(r, "Q2") {
		t.Errorf("list row = %q", r)
	}
	if !strings.HasPrefix(headerRow(rows, "CI"), " CI:       in merge queue, checks running, 2nd in line, 12m ago, ~8m left · 1/1 done") {
		t.Errorf("CI row = %q", headerRow(rows, "CI"))
	}

	s.Items[1].MergeQueue = &model.MergeQueue{State: "queued", Position: 1}
	m.SetSnapshot(s)
	if got := headerRow(m.View(130, 16), "CI"); !strings.Contains(got, "queued for merge, 1st in line") {
		t.Errorf("CI row = %q", got)
	}
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd"} {
		if got := ordinal(n); got != want {
			t.Errorf("ordinal(%d) = %s, want %s", n, got, want)
		}
	}
}

func TestMergeQueueRow(t *testing.T) {
	m, be := newModel()
	s := snapshot()
	s.Items[1].MergeQueue = &model.MergeQueue{State: "awaiting_checks", Position: 2, URL: "https://github.com/org/repo/queue/main"}
	s.Items[1].Checks[0].State = model.Passed
	s.Items[1].Checks[0].URL = "u/unit"
	m.SetSnapshot(s)
	keys(m, "l")
	rows := m.View(100, 16)
	want := []string{" Merge queue · 1", "›Q merge queue", " Passed · 1", " √ unit"}
	body := listRows(rows)
	for i, prefix := range want {
		if i >= len(body) || !strings.HasPrefix(body[i], prefix) {
			t.Errorf("list row %d: want prefix %q in\n%s", i, prefix, strings.Join(body, "\n"))
		}
	}
	if !strings.Contains(body[1], "checks running  GitHub") {
		t.Errorf("queue row = %q", body[1])
	}
	if !strings.Contains(rows[4], "1/1 done") {
		t.Errorf("the queue row counts as a check: %q", rows[4])
	}

	// enter opens the queue; b does not set a bell on it.
	keys(m, kEnter, "b")
	if len(be.opened) != 1 || be.opened[0] != "https://github.com/org/repo/queue/main" {
		t.Errorf("opened %v", be.opened)
	}
	if len(be.sent) != 0 || !strings.Contains(m.View(100, 16)[15], "no bell of its own") {
		t.Errorf("b on the queue row sent %+v", be.sent)
	}
	keys(m, "j", kEnter)
	if len(be.opened) != 2 || be.opened[1] != "u/unit" {
		t.Errorf("j then enter opened %v", be.opened)
	}

	// Once the PR leaves the queue, the row goes away.
	s.Items[1].MergeQueue = nil
	m.SetSnapshot(s)
	if got := strings.Join(m.View(100, 16), "\n"); strings.Contains(got, "merge queue") {
		t.Errorf("queue row still shown:\n%s", got)
	}
}

func TestCopyWithoutLink(t *testing.T) {
	m, be := newModel()
	keys(m, "G", "k", "Y") // tide: pending, no URL
	if len(be.copied) != 0 || !strings.Contains(m.View(90, 16)[15], "no link to copy") {
		t.Errorf("copied %v, footer %q", be.copied, m.View(90, 16)[15])
	}
}

func TestLabels(t *testing.T) {
	m, _ := newModel()
	s := snapshot()
	s.Items[0].Labels = []model.Label{{Name: "lgtm", Color: "0e8a16"}, {Name: "do-not-merge/hold", Color: "fbca04"}}
	m.SetSnapshot(s)
	rows := m.View(90, 16)
	if got := headerRow(rows, "labels"); got != " labels:   lgtm · do-not-merge/hold" {
		t.Errorf("label row = %q", got)
	}
	if top := boxTop(rows); !strings.HasPrefix(rows[top-2], " labels:") || !strings.HasPrefix(listRows(rows)[0], " Failed · 1") {
		t.Errorf("rows around the labels:\n%s", strings.Join(rows, "\n"))
	}
	// No labels: no labels row.
	keys(m, "l")
	if got := headerRow(m.View(90, 16), "labels"); got != "" {
		t.Errorf("labels row without labels = %q", got)
	}

	// Labels are bold in their color: kept when readable, lightened just
	// enough when not (darkened on the light flavor); bad colors fall back.
	defer UseTheme(DefaultTheme)
	if got := labelStyle("fbca04"); got != sBold+fg("fbca04") {
		t.Errorf("yellow = %q", got)
	}
	for _, name := range ThemeNames() {
		UseTheme(name)
		for _, c := range []string{"0e8a16", "000000", "b60205", "ffffff", "1d76db"} {
			out := readable(c, theme.base)
			if r := contrast(out, theme.base); r < minContrast {
				t.Errorf("%s: %s became %s, contrast %.1f", name, c, out, r)
			}
		}
	}
	UseTheme("frappe")
	if out := readable("0e8a16", theme.base); out == "0e8a16" || !strings.HasPrefix(labelStyle("0e8a16"), sBold) {
		t.Errorf("dark green kept as is on frappe: %s", out)
	}
	for _, bad := range []string{"", "xyz", "12345", "1234567"} {
		if got := labelStyle(bad); got != sBold+sText {
			t.Errorf("labelStyle(%q) = %q", bad, got)
		}
	}
}

// headerRow returns the header row with the given label ("CI", "alerts"),
// or "".
func headerRow(rows []string, label string) string {
	for _, r := range rows {
		if strings.HasPrefix(r, " "+label+":") {
			return r
		}
	}
	return ""
}

// boxTop returns the row of the list box's top border, or -1.
func boxTop(rows []string) int {
	for i, r := range rows {
		if strings.HasPrefix(r, "┌") {
			return i
		}
	}
	return -1
}

// listRows returns the list's rows: what lies between the column header
// (the line after the box's top border) and the box's bottom border,
// without the side borders.
func listRows(rows []string) []string {
	var out []string
	state := 0 // 0: before the box, 1: on its column header, 2: in its rows
	for _, r := range rows {
		switch {
		case state == 0 && strings.HasPrefix(r, "┌"):
			state = 1
		case state == 1:
			state = 2
		case state == 2 && strings.HasPrefix(r, "└"):
			return out
		case state == 2:
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(r, "│"), "│"))
		}
	}
	return out
}

func TestStyle(t *testing.T) {
	m, _ := newModel()
	m.Color = true
	rows := m.View(90, 16)
	// The breadcrumb starts with the list's name, bold in the accent.
	if !strings.Contains(rows[1], sBold+sAccent+" PRs") {
		t.Errorf("breadcrumb not in the accent: %q", rows[1])
	}
	// The selected row is a bar across the whole list.
	sel := ""
	for _, r := range rows {
		if strings.Contains(r, "e2e-aws-ovn") {
			sel = r
		}
	}
	if !strings.Contains(sel, bgSelect) || strings.Contains(sel, "›") {
		t.Errorf("selected row = %q", sel)
	}
	// Panels: rounded corners with the fancy icons, square with safe ones.
	keys(m, "?")
	model.UseIcons("fancy")
	fancy := strings.Join(m.View(120, 40), "\n")
	model.UseIcons("safe")
	safe := strings.Join(m.View(120, 40), "\n")
	if !strings.Contains(fancy, "╭") || !strings.Contains(safe, "┌") || strings.Contains(safe, "╭") {
		t.Error("panel corners do not follow the icon set")
	}
	if !strings.Contains(fancy, bgOverlay) || !strings.Contains(fancy, bgAccent+sBold+sOnAccent+" Keybindings ") {
		t.Error("panel lacks its background or title chip")
	}
}

func TestNoColorMarkers(t *testing.T) {
	m, _ := newModel() // colors off
	rows := m.View(90, 16)
	if !strings.HasPrefix(listRows(rows)[1], "›") {
		t.Errorf("selected row not marked without colors: %q", listRows(rows)[1])
	}
	for _, r := range rows {
		if strings.Contains(r, "\x1b[") {
			t.Fatalf("escape sequence without colors: %q", r)
		}
	}
}

func TestFooterHints(t *testing.T) {
	m, _ := newModel()
	// Wide: every hint, in order, saying what each key does.
	wide := m.View(220, 16)[15]
	want := "h/l PR · j/k job · enter open · b bell · v comments · ? help"
	if !strings.Contains(wide, want) {
		t.Errorf("wide footer = %q", wide)
	}
	// The comments list has its own keys.
	keys(m, "v")
	want = "h/l PR · j/k line · enter open · e expand · r reply · b bell · v checks · ? help"
	if wide := m.View(220, 16)[15]; !strings.Contains(wide, want) {
		t.Errorf("wide footer, comments = %q", wide)
	}
	// 60 columns: the least important hints give way, the line fits beside
	// the connection status, and "? help" stays.
	narrow := m.View(60, 16)[15]
	if !strings.Contains(narrow, "? help") || !strings.Contains(narrow, "enter open") || !strings.Contains(narrow, "connected") {
		t.Errorf("60-column footer = %q", narrow)
	}
	if strings.Contains(narrow, "expand") || strings.Contains(narrow, "…") {
		t.Errorf("60-column footer keeps a low-priority hint or cuts one: %q", narrow)
	}
	keys(m, "v")
	// Very narrow: only "? help" is left.
	if got := hintLine(10, viewChecks, false).plain(); got != "  ? help" {
		t.Errorf("tiny footer = %q", got)
	}
	// Keys stand out in the accent.
	if l := hintLine(200, viewChecks, false); l[1].style != sBold+sAccent || l[1].text != "esc" {
		t.Errorf("key style = %+v", l[1])
	}
}

func TestUnseenMarks(t *testing.T) {
	m, be := newModel()
	s := snapshot()
	s.Items[1].Unseen = true
	m.SetSnapshot(s)
	rows := m.View(120, 16)
	if !strings.Contains(rows[0], "│  1 changed") {
		t.Errorf("title = %q", rows[0])
	}
	if r := prListRow(m, "repo#131"); !strings.HasPrefix(r, "│ •") || strings.HasPrefix(prListRow(m, "repo#123"), "│›•") {
		t.Errorf("list rows = %q, %q", r, prListRow(m, "repo#123"))
	}

	// Keys in another PR's view don't mark it seen; on the list, moving
	// onto it doesn't either; opening it does, once.
	keys(m, "j")
	if len(be.sent) != 0 {
		t.Fatalf("sent %+v while in another PR", be.sent)
	}
	keys(m, kEsc, "j", "k", "j")
	if len(be.sent) != 0 || m.active != "pr:org/repo#131" {
		t.Fatalf("sent %+v on the list, at %s", be.sent, m.active)
	}
	keys(m, kEnter, "j", "k")
	if len(be.sent) != 1 || be.sent[0].Op != ipc.OpSeen || be.sent[0].ID != "pr:org/repo#131" {
		t.Fatalf("sent %+v, want one seen", be.sent)
	}

	// Once the daemon cleared it, a new change is reported again.
	s.Items[1].Unseen = false
	m.SetSnapshot(s)
	s2 := snapshot()
	s2.Items[1].Unseen = true
	m.SetSnapshot(s2)
	keys(m, "j")
	if len(be.sent) != 2 || be.sent[1].Op != ipc.OpSeen {
		t.Errorf("sent %+v, want a second seen", be.sent)
	}
}

// withComments gives #123 comments read 30 minutes ago: two new ones (in
// the conversation and on a.go:3), an older open thread and a resolved one.
func withComments(s *model.Snapshot) *model.Snapshot {
	c := func(id, author string, ago time.Duration) model.Comment {
		return model.Comment{ID: id, Author: author, Body: "about " + id, CreatedAt: now.Add(-ago), URL: "u/" + id}
	}
	it := &s.Items[0]
	it.CommentsReadAt = now.Add(-30 * time.Minute)
	it.Threads = []model.Thread{
		{ID: model.ConversationID, Total: 9, Comments: []model.Comment{c("c1", "bob", time.Hour), c("c2", "ci-robot", 5*time.Minute)}},
		{ID: "T1", Path: "a.go", Line: 3, Total: 2, Comments: []model.Comment{c("r1", "me", 2*time.Hour), c("r2", "alice", 10*time.Minute)}},
		{ID: "T2", Path: "b.go", Line: 7, Resolved: true, Total: 1, Comments: []model.Comment{c("s1", "alice", 3*time.Hour)}},
		{ID: "T3", Path: "c.go", Line: 1, Outdated: true, Total: 1, Comments: []model.Comment{c("x1", "carol", 2*time.Hour)}},
	}
	return s
}

func TestCommentsList(t *testing.T) {
	m, be := newModel()
	m.SetSnapshot(withComments(snapshot()))
	rows := m.View(100, 20)
	// The title bar counts other PRs' comments in a PR's view; the list
	// counts them all.
	m.inPR = false
	title := m.View(100, 20)[0]
	m.inPR = true
	if r := prListRow(m, "repo#123"); !strings.Contains(title, "│  2 new comments") || strings.Contains(rows[0], "new comment") || !slices.Contains(strings.Fields(r), "2") {
		t.Errorf("list title = %q, PR title = %q, list row = %q", title, rows[0], r)
	}
	if c := headerRow(rows, "comments"); c != " comments: 2 new comments · 2 unresolved threads" || !strings.Contains(rows[boxTop(rows)-1], "Comments 2 new") {
		t.Errorf("comments row = %q", c)
	}

	keys(m, "v")
	rows = m.View(100, 20)
	if !strings.Contains(strings.Join(rows, "\n"), "[Comments 2 new]") {
		t.Errorf("list title missing:\n%s", strings.Join(rows, "\n"))
	}
	want := []string{" New · 2", "›• conversation · 9 · 1 new  about c2", " • a.go:3 · 2 · 1 new  about r2", " Open · 1", " c c.go:1 outdated · 1", " Resolved · 1", " √ b.go:7 · 1"}
	body := listRows(rows)
	for i, prefix := range want {
		if i >= len(body) || !strings.HasPrefix(body[i], prefix) {
			t.Errorf("row %d: want prefix %q in\n%s", i, prefix, strings.Join(body, "\n"))
		}
	}
	if f := strings.Fields(body[1]); f[len(f)-3] != "ci-robot" || f[len(f)-2] != "5m" {
		t.Errorf("row 1 = %q", body[1])
	}

	// The key press marked the comments read, once.
	var reads int
	for _, c := range be.sent {
		if c.Op == ipc.OpCommentsRead && c.ID == "pr:org/repo#123" {
			reads++
		}
	}
	if reads != 1 {
		t.Errorf("comments_read sent %d times: %+v", reads, be.sent)
	}

	// Keys act on the selected thread.
	keys(m, "j", kEnter, "Y", "b")
	if be.opened[0] != "u/r2" || be.copied[0] != "u/r2" {
		t.Errorf("opened %v, copied %v", be.opened, be.copied)
	}
	last := be.sent[len(be.sent)-1]
	if last.Op != ipc.OpThreadAlerts || last.Thread != "T1" || !*last.On {
		t.Errorf("b sent %+v", last)
	}

	// Once the daemon has them read, they stay new for this visit...
	s := withComments(snapshot())
	s.Items[0].CommentsReadAt = now
	s.Items[0].WatchedThreads = []string{"T1"}
	m.SetSnapshot(s)
	if body := listRows(m.View(100, 20)); !strings.HasPrefix(body[0], " New · 2") || !strings.Contains(body[2], "a.go:3 "+bellIcon) {
		t.Errorf("same visit:\n%s", strings.Join(body, "\n"))
	}
	if rows := m.View(100, 20); strings.Contains(rows[0], commentMark()+" 2") || strings.Contains(rows[1], commentMark()+" 2") {
		t.Errorf("read comments still counted: %q / %q", rows[0], rows[1])
	}
	// ...and not on the next one.
	keys(m, "l", "h")
	body = listRows(m.View(100, 20))
	if !strings.HasPrefix(body[0], " Open · 3") || !strings.HasPrefix(body[1], "›c a.go:3 "+bellIcon+" · 2") || !strings.HasPrefix(body[2], " c conversation · 9") {
		t.Errorf("next visit:\n%s", strings.Join(body, "\n"))
	}

	// Find searches thread names, authors and text.
	keys(m, "/", "c", "a", "r", "o", "l", kEnter)
	if _, th := m.selectedThread(); th == nil || th.ID != "T3" {
		t.Errorf("find selected %+v", th)
	}
	keys(m, "v")
	if !strings.HasPrefix(listRows(m.View(100, 20))[0], " Failed · 1") {
		t.Error("v did not switch back to checks")
	}
}

func TestWrap(t *testing.T) {
	got := wrap("one two three four\n\n\n  indented words here\nabcdefghijklmnop", 10)
	want := []string{"one two", "three four", "", "  indented", "  words", "  here", "abcdefghij", "klmnop"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("wrap = %q", got)
	}
}

func TestOpensOnComments(t *testing.T) {
	m := NewModel(&fakeBackend{})
	m.now = func() time.Time { return now }
	m.Color = false
	m.SetConnected(true)
	m.SetSnapshot(withComments(snapshot()))
	// ghwatch opens on the PR list; a PR opens on its comments.
	if rows := m.View(100, 20); !strings.Contains(rows[1], " PRs") || !strings.HasPrefix(listRows(rows)[0], " Open · 2") {
		t.Errorf("first screen:\n%s", strings.Join(rows, "\n"))
	}
	keys(m, kEnter)
	rows := m.View(100, 20)
	if !strings.Contains(rows[boxTop(rows)-1], "[Comments 2 new]") || !strings.HasPrefix(listRows(rows)[0], " New · 2") {
		t.Errorf("PR screen:\n%s", strings.Join(rows, "\n"))
	}
}

func TestThemes(t *testing.T) {
	defer UseTheme(DefaultTheme)
	if err := UseTheme("dracula"); err == nil {
		t.Error("unknown theme accepted")
	}
	// Every color that carries content reads well on the dark flavors'
	// base (WCAG's 4.5:1); Overlay 1 and Surface 2 are only decoration.
	for _, name := range []string{"frappe", "macchiato", "mocha"} {
		f := themes[name]
		for role, c := range map[string]string{"text": f.text, "subtext1": f.subtext1, "subtext0": f.subtext0,
			"blue": f.blue, "sapphire": f.sapphire, "red": f.red, "green": f.green, "yellow": f.yellow,
			"peach": f.peach, "mauve": f.mauve} {
			if r := contrast(c, f.base); r < 4.5 {
				t.Errorf("%s %s: contrast %.1f", name, role, r)
			}
		}
		if r := contrast(f.text, f.surface1); r < 4.5 {
			t.Errorf("%s: selected row contrast %.1f", name, r)
		}
	}
	if err := UseTheme("mocha"); err != nil || sText != fg("cdd6f4") || bgSelect != bg("45475a") {
		t.Errorf("mocha: %v %q", err, sText)
	}
}

func TestLifecycleChip(t *testing.T) {
	m, _ := newModel()
	rows := m.View(100, 16)
	if !strings.HasPrefix(rows[3], " [OPEN] Fix lease renewal race  org/repo#123") {
		t.Errorf("open header = %q", rows[3])
	}
	// A long title gives way, the reference does not.
	s := snapshot()
	s.Items[0].Title = strings.Repeat("very long title ", 10)
	m.SetSnapshot(s)
	if got := m.View(80, 16)[3]; !strings.Contains(got, "…  org/repo#123") {
		t.Errorf("long title header = %q", got)
	}
	keys(m, "l", "l")
	rows = m.View(100, 16)
	if !strings.HasPrefix(rows[3], " [MERGED] Docs  acme/infra#58") || strings.Contains(rows[4], "merged") {
		t.Errorf("merged header = %q / %q", rows[3], rows[4])
	}
	// Not fetched yet: no state to show.
	s = snapshot()
	s.Items[2].HeadSHA = ""
	m.SetSnapshot(s)
	if rows := m.View(100, 16); strings.Contains(rows[3], "[") {
		t.Errorf("unfetched header = %q", rows[3])
	}
	// The chips' text (the base color) reads well on them.
	for _, name := range []string{"frappe", "macchiato", "mocha"} {
		f := themes[name]
		for _, c := range []string{f.green, f.mauve, f.red} {
			if r := contrast(f.base, c); r < 4.5 {
				t.Errorf("%s chip %s: contrast %.1f", name, c, r)
			}
		}
	}
}

func TestReply(t *testing.T) {
	m, be := newModel()
	m.SetSnapshot(withComments(snapshot()))
	keys(m, "r")
	if len(be.edited) != 0 || !strings.Contains(m.View(100, 20)[19], "press v") {
		t.Fatalf("r in the checks list: edited %v, footer %q", be.edited, m.View(100, 20)[19])
	}

	// On the conversation: a new comment, asked before posting.
	be.edits = []string{"Looks good\nthanks\n"}
	keys(m, "v", "r")
	if m.mode != modeConfirm || m.confirmMsg != "Comment on org/repo#123 (2 lines)?" {
		t.Fatalf("mode %v, confirm %q", m.mode, m.confirmMsg)
	}
	sent := len(be.sent)
	keys(m, "n") // declined: kept as a draft
	if len(be.sent) != sent {
		t.Fatalf("declined reply sent: %+v", be.sent[sent:])
	}
	be.edits = []string{"Looks good, thanks"}
	keys(m, "r")
	if be.edited[len(be.edited)-1] != "Looks good\nthanks" {
		t.Errorf("draft not reopened: %q", be.edited)
	}
	keys(m, "y")
	last := be.sent[len(be.sent)-1]
	if last.Op != ipc.OpReply || last.Thread != model.ConversationID || last.Body != "Looks good, thanks" {
		t.Fatalf("sent %+v", last)
	}
	m.Done(last, "commented on org/repo#123", nil) // posted: the draft goes
	be.edits = []string{""}
	keys(m, "r")
	if be.edited[len(be.edited)-1] != "" || m.mode != modeNormal || !strings.Contains(m.View(100, 20)[19], "nothing written") {
		t.Errorf("after posting: editor got %q, mode %v", be.edited[len(be.edited)-1], m.mode)
	}

	// On a code thread: a reply in it; a failed post keeps the draft.
	be.edits = []string{"done"}
	keys(m, "j", "r")
	if m.confirmMsg != "Reply on a.go:3 (1 line)?" {
		t.Fatalf("confirm %q", m.confirmMsg)
	}
	keys(m, "y")
	last = be.sent[len(be.sent)-1]
	m.Done(last, "", errors.New("github: 403 forbidden"))
	be.edits = []string{"done"}
	keys(m, "r")
	if be.edited[len(be.edited)-1] != "done" {
		t.Errorf("failed reply's draft lost: %q", be.edited)
	}
	keys(m, kEsc)

	// The editor failing says so.
	be.edits = nil
	keys(m, "r")
	if m.mode != modeNormal || !strings.Contains(m.View(100, 20)[19], "no editor") {
		t.Errorf("editor error not shown: %q", m.View(100, 20)[19])
	}
}

func TestResolve(t *testing.T) {
	m, be := newModel()
	m.SetSnapshot(withComments(snapshot()))
	keys(m, "v", "R") // the conversation
	if m.mode != modeNormal || !strings.Contains(m.View(100, 20)[19], "cannot be resolved") {
		t.Fatalf("R on the conversation: %q", m.View(100, 20)[19])
	}
	keys(m, "j", "R", "y") // a.go:3, unresolved
	last := be.sent[len(be.sent)-1]
	if last.Op != ipc.OpResolve || last.Thread != "T1" || !*last.On {
		t.Errorf("resolve sent %+v", last)
	}
	keys(m, "G", "R") // b.go:7, resolved
	if m.confirmMsg != "Unresolve b.go:7?" {
		t.Errorf("confirm %q", m.confirmMsg)
	}
	keys(m, "y")
	if last := be.sent[len(be.sent)-1]; last.Thread != "T2" || *last.On {
		t.Errorf("unresolve sent %+v", last)
	}
	// In the checks list, R still re-runs failed CI.
	keys(m, "v", "R")
	if m.confirmMsg != "Re-run the failed CI of org/repo#123?" {
		t.Errorf("R in the checks list: %q", m.confirmMsg)
	}
}

func TestLegend(t *testing.T) {
	m, _ := newModel()
	keys(m, "?")
	if screen := strings.Join(m.View(100, 30), "\n"); !strings.Contains(screen, "[Keybindings]") || strings.Contains(screen, "Marks") {
		t.Fatalf("first page:\n%s", screen)
	}
	keys(m, kTab)
	screen := strings.Join(m.View(100, 30), "\n")
	if !strings.Contains(screen, "[Legend]") || m.mode != modeHelp {
		t.Fatalf("tab did not show the legend:\n%s", screen)
	}
	// Every icon and mark, with its meaning, in full.
	for _, sec := range m.legend() {
		for _, e := range sec.keys {
			if !strings.Contains(screen, e.key) || !strings.Contains(screen, e.desc) {
				t.Errorf("legend lacks %q %q:\n%s", e.key, e.desc, screen)
			}
		}
	}
	keys(m, kTab)
	if !strings.Contains(strings.Join(m.View(100, 30), "\n"), "This PR") {
		t.Error("tab did not go back to the keys")
	}
	keys(m, "x")
	if m.mode != modeNormal {
		t.Error("any other key should close the panel")
	}
	keys(m, "?")
	if m.helpPage != 0 {
		t.Error("? should open on the keys")
	}
}

func TestCIRow(t *testing.T) {
	m, _ := newModel()
	ci := func(checks ...model.Check) string {
		s := snapshot()
		s.Items[0].Checks = checks
		m.SetSnapshot(s)
		row := headerRow(m.View(120, 20), "CI")
		row, _, _ = strings.Cut(row, " · on a1b2c3d")
		return row
	}
	req := func(c model.Check) model.Check { c.Required = true; return c }
	for _, tc := range []struct {
		checks []model.Check
		want   string
	}{
		{[]model.Check{{Name: "a", State: model.Failed}, {Name: "b", State: model.Passed}}, " CI:       2/2 done · 1 failing"},
		{[]model.Check{req(model.Check{Name: "a", State: model.Passed}), {Name: "b", State: model.Failed}}, " CI:       2/2 done · 1 failing, none required"},
		{[]model.Check{req(model.Check{Name: "a", State: model.Failed}), {Name: "b", State: model.Failed}, {Name: "c", State: model.Pending}}, " CI:       2/3 done · 2 failing (1 required) · 1 running"},
		{nil, " CI:       no checks reported yet"},
	} {
		if got := ci(tc.checks...); got != tc.want {
			t.Errorf("CI row = %q, want %q", got, tc.want)
		}
	}
}

func TestShortScreenKeepsFooter(t *testing.T) {
	m, _ := newModel()
	s := withComments(snapshot())
	s.Items[0].Labels = []model.Label{{Name: "lgtm", Color: "0e8a16"}}
	m.SetSnapshot(s)
	rows := m.View(100, 11)
	if !strings.Contains(rows[10], "connected") || headerRow(rows, "CI") == "" || headerRow(rows, "labels") != "" {
		t.Errorf("short screen:\n%s", strings.Join(rows, "\n"))
	}
	if top := boxTop(rows); top < 0 || len(listRows(rows)) == 0 {
		t.Errorf("no list on a short screen:\n%s", strings.Join(rows, "\n"))
	}
}

func TestListTabs(t *testing.T) {
	m, _ := newModel()
	m.SetSnapshot(withComments(snapshot()))
	tabs := func() string { rows := m.View(100, 24); return rows[boxTop(rows)-1] }
	// Checks shown: its tab is bracketed (highlighted with colors), and
	// each tab carries its own count.
	if got := tabs(); got != "  Comments 2 new   [Checks 1 failing]   v switches" {
		t.Errorf("checks tabs = %q", got)
	}
	keys(m, "v")
	if got := tabs(); got != " [Comments 2 new]   Checks 1 failing    v switches" {
		t.Errorf("comments tabs = %q", got)
	}
	// Nothing failing: the running jobs; nothing new: no count.
	s := snapshot()
	s.Items[0].Checks[1].State = model.Passed
	m.SetSnapshot(s)
	if got := tabs(); got != " [Comments]   Checks 2 running    v switches" {
		t.Errorf("tabs = %q", got)
	}
	row := boxTop(m.View(100, 24)) - 1
	m.Color = true
	if got := m.View(100, 24)[row]; !strings.Contains(got, bgAccent+sBold+sOnAccent+" Comments") {
		t.Errorf("active tab not highlighted: %q", got)
	}
}

func TestThreadNames(t *testing.T) {
	ts := []model.Thread{
		{ID: model.ConversationID},
		{ID: "a", Path: "docs/x/prd.md", Line: 3},
		{ID: "b", Path: "docs/y/prd.md", Line: 7},
		{ID: "c", Path: "pkg/main.go", Line: 1},
		{ID: "d", Path: "pkg/main.go", Line: 9},
		{ID: "e", Path: "README.md"},
	}
	got := threadNames(ts)
	want := map[string]string{model.ConversationID: "conversation", "a": "x/prd.md:3", "b": "y/prd.md:7", "c": "main.go:1", "d": "main.go:9", "e": "README.md"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: %q, want %q", id, got[id], w)
		}
	}
}

func TestCheckRowTags(t *testing.T) {
	m, _ := newModel()
	s := snapshot()
	s.Items[0].Checks[0].Source = "GitHub Advanced Security"
	s.Items[0].WatchedChecks = []string{"e2e-metal-ipi"}
	m.SetSnapshot(s)
	body := listRows(m.View(100, 20))
	// opt follows the name (after its bell); long sources are shortened.
	if !strings.HasPrefix(body[3], " * e2e-metal-ipi "+bellIcon+" opt ") {
		t.Errorf("optional job row = %q", body[3])
	}
	if !strings.Contains(strings.Join(body, "\n"), "GH Security") {
		t.Errorf("source not shortened:\n%s", strings.Join(body, "\n"))
	}
	// Times are neutral: only the icon carries the state's color.
	m.Color = true
	for _, r := range m.View(100, 20) {
		if strings.Contains(r, "running 23m") && strings.Contains(r, sYellow+padLeft("running 23m", timeW)) {
			t.Errorf("running time in the state color: %q", r)
		}
	}
}

func TestAddedRow(t *testing.T) {
	m, _ := newModel()
	s := snapshot()
	s.Items[0].Added = []string{model.AddedReview, model.AddedAssigned}
	m.SetSnapshot(s)
	if got := headerRow(m.View(100, 24), "added"); got != " added:    automatically: your review was requested, assigned to you" {
		t.Errorf("added row = %q", got)
	}
	keys(m, "l") // added by hand: no row
	if got := headerRow(m.View(100, 24), "added"); got != "" {
		t.Errorf("added row for a PR added by hand = %q", got)
	}
}

func TestNotice(t *testing.T) {
	m := NewModel(&fakeBackend{})
	m.now = func() time.Time { return now }
	m.Color = false
	m.SetConnected(true)
	s := snapshot()
	s.Notice, s.NoticeAt = "added org/repo#9", now.Add(-time.Hour)
	m.SetSnapshot(s)
	footer := func() string { return m.View(100, 20)[19] }
	if strings.Contains(footer(), "added org/repo#9") {
		t.Errorf("an old notice was shown at start: %q", footer())
	}
	s = snapshot()
	s.Notice, s.NoticeAt = "removed org/repo#9: no longer requests your review", now
	m.SetSnapshot(s)
	if !strings.Contains(footer(), "removed org/repo#9: no longer requests your review") {
		t.Errorf("new notice not shown: %q", footer())
	}
}

func TestReviewRow(t *testing.T) {
	m, _ := newModel()
	row := func(r model.MyReview) string {
		s := snapshot()
		s.Items[0].Review = r
		m.SetSnapshot(s)
		return headerRow(m.View(120, 24), "review")
	}
	for _, tc := range []struct {
		r    model.MyReview
		want string
	}{
		{model.MyReview{}, ""},
		{model.MyReview{Requested: true}, " review:   requested from you · not reviewed yet · s to review"},
		{model.MyReview{Requested: true, Team: "infra-reviewers"}, " review:   requested from infra-reviewers · not reviewed yet · s to review"},
		{model.MyReview{State: "approved", At: now.Add(-2 * time.Hour)}, " review:   you approved · 2h00m ago"},
		{model.MyReview{Requested: true, State: "approved", At: now.Add(-50 * time.Hour)}, " review:   requested from you again · you approved · 2d2h ago"},
		{model.MyReview{State: "changes_requested", At: now.Add(-3 * time.Minute)}, " review:   you requested changes · 3m ago"},
		{model.MyReview{Requested: true, State: "pending"}, " review:   requested from you · your review is a draft, not submitted · s submits it"},
	} {
		if got := row(tc.r); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.r, got, tc.want)
		}
	}
}

func TestExpandThread(t *testing.T) {
	m, be := newModel()
	s := withComments(snapshot())
	th := &s.Items[0].Threads[1] // a.go:3: r1 (me, 1 line), r2 (alice, 3 lines)
	th.Total = 4                 // two older comments were not fetched
	th.Comments[1].Body = "about r2\n\nsecond paragraph"
	m.SetSnapshot(s)
	keys(m, "e")
	if !strings.Contains(m.View(100, 20)[19], "press v") {
		t.Errorf("e in the checks list: footer %q", m.View(100, 20)[19])
	}
	m.flash = "" // the test clock stands still: clear the message
	view := func() []string { return listRows(m.View(100, 24)) }
	at := func() string {
		_, th, c := m.selectedComment()
		ts := m.threads(m.current())
		p := m.selPos(m.current(), ts)
		if c == nil {
			return th.ID
		}
		return fmt.Sprintf("%s/%d", c.ID, p.line)
	}

	// Folded, j goes from thread to thread; no J/K hint.
	keys(m, "v", "j")
	if at() != "T1" || strings.Contains(m.View(140, 24)[23], "J/K") {
		t.Fatalf("at %s, footer %q", at(), m.View(140, 24)[23])
	}
	keys(m, "e") // expand a.go:3
	body := view()
	want := []string{" New · 2", " • conversation", "›• a.go:3 · 4 · 1 new", "   │   a.go:3", "   │   ⋯ 2 earlier comments on GitHub",
		"   │   me · 2h00m ago", "   │     about r1", "   │ • alice · 10m ago", "   │     about r2", "   │", "   │     second paragraph", " Open · 1"}
	for i, prefix := range want {
		if i >= len(body) || !strings.HasPrefix(body[i], prefix) {
			t.Errorf("row %d: want prefix %q in\n%s", i, prefix, strings.Join(body, "\n"))
		}
	}
	// Inside the thread, the footer offers J/K.
	if !strings.Contains(m.View(140, 24)[23], "J/K next/prev comment") {
		t.Errorf("no J/K hint inside the thread: %q", m.View(140, 24)[23])
	}

	// j goes line by line: r1's header and text, then r2's.
	var path []string
	for i := 0; i < 6; i++ {
		keys(m, "j")
		path = append(path, at())
	}
	if got := strings.Join(path, " "); got != "r1/0 r1/1 r2/0 r2/1 r2/2 r2/3" {
		t.Errorf("j went %s", got)
	}
	// The cursor line is marked, and its comment has the bar.
	body = view()
	row := func(prefix string) int {
		for i, l := range body {
			if strings.HasPrefix(l, prefix) {
				return i
			}
		}
		return -1
	}
	cur, bar, other := row("   ›     second paragraph"), row("   ┃ • alice"), row("   │   me")
	if cur < 0 || bar < 0 || other < 0 || bar > cur || other > bar {
		t.Errorf("cursor or bar:\n%s", strings.Join(body, "\n"))
	}
	// The rows below the cursor stay in view: the next threads show.
	if cur+scrollOff >= len(body) || !strings.HasPrefix(body[cur+1], " Open · 1") {
		t.Errorf("no context below the cursor:\n%s", strings.Join(body, "\n"))
	}
	// Keys act on the comment under the cursor, or its thread.
	keys(m, kEnter, "Y", "b")
	if be.opened[len(be.opened)-1] != "u/r2" || be.copied[len(be.copied)-1] != "u/r2" {
		t.Errorf("opened %v, copied %v", be.opened, be.copied)
	}
	if last := be.sent[len(be.sent)-1]; last.Op != ipc.OpThreadAlerts || last.Thread != "T1" {
		t.Errorf("b on a comment line sent %+v", last)
	}

	// K goes to the comment's header first, then the previous comment's;
	// J goes header to header, then on to the next thread.
	keys(m, "K")
	if at() != "r2/0" {
		t.Errorf("K from inside r2: %s", at())
	}
	keys(m, "K")
	if at() != "r1/0" {
		t.Errorf("K from r2's header: %s", at())
	}
	keys(m, "J", "J")
	if at() != "T3" {
		t.Errorf("J past the last comment: %s", at())
	}
	if strings.Contains(m.View(140, 24)[23], "J/K") {
		t.Errorf("J/K hint outside a thread: %q", m.View(140, 24)[23])
	}

	// e from a comment line folds its thread and puts the cursor on it.
	keys(m, "K", "j", "j", "e")
	if at() != "T1" {
		t.Errorf("after folding, at %s", at())
	}
	if body := view(); strings.Contains(strings.Join(body, "\n"), "│") {
		t.Errorf("folded thread still expanded:\n%s", strings.Join(body, "\n"))
	}
}

func TestLongComment(t *testing.T) {
	m, _ := newModel()
	s := withComments(snapshot())
	var long []string
	for i := 1; i <= 30; i++ {
		long = append(long, fmt.Sprintf("line %d", i))
	}
	s.Items[0].Threads[1].Comments[0].Body = strings.Join(long, "\n")
	m.SetSnapshot(s)
	keys(m, "v", "j", "e", "j") // r1's header
	for i := 0; i < 25; i++ {
		keys(m, "j")
	}
	// The cursor is on "line 25": the list scrolled to keep it in view.
	body := strings.Join(listRows(m.View(100, 20)), "\n")
	if !strings.Contains(body, "   ›     line 25") || strings.Contains(body, "line 1\n") {
		t.Errorf("cursor not in view:\n%s", body)
	}
	keys(m, "J") // to r2's header, past the rest of r1
	if _, _, c := m.selectedComment(); c == nil || c.ID != "r2" {
		t.Errorf("J landed on %+v", c)
	}
}

func TestJumpGroups(t *testing.T) {
	m, _ := newModel() // checks: Failed (1), Running (2), Passed (1)
	name := func() string { _, c := m.selected(); return c.Name }
	keys(m, "J")
	if name() != "e2e-metal-ipi" {
		t.Errorf("J to Running: %s", name())
	}
	keys(m, "j", "K") // tide, then the start of Running
	if name() != "e2e-metal-ipi" {
		t.Errorf("K to the start of the group: %s", name())
	}
	keys(m, "K")
	if name() != "e2e-aws-ovn" {
		t.Errorf("K to the previous group: %s", name())
	}
	keys(m, "J", "J", "J")
	if name() != "lint" {
		t.Errorf("J past the last group: %s", name())
	}
}

func TestCodeLines(t *testing.T) {
	hunk := "@@ -10,6 +10,7 @@ func renew() {\n \tmu.Lock()\n \tdefer mu.Unlock()\n-\tif expired() {\n+\tif expired(now) {\n+\t\treturn errExpired\n \t}"
	plain := func(ls []line) []string {
		var out []string
		for _, l := range ls {
			out = append(out, l.plain())
		}
		return out
	}
	// One commented line: it, and three lines before it.
	got := plain(codeLines(model.Thread{Line: 13, Hunk: hunk}, 80))
	want := []string{"-    if expired() {", "+    if expired(now) {", "+        return errExpired", "     }"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("one line:\n%s", strings.Join(got, "\n"))
	}
	// A range: all its lines, and three before.
	got = plain(codeLines(model.Thread{StartLine: 11, Line: 13, Hunk: hunk}, 80))
	if len(got) != 6 || got[0] != "     mu.Lock()" {
		t.Errorf("range:\n%s", strings.Join(got, "\n"))
	}
	// Cut to the width; nothing without a hunk.
	if got := plain(codeLines(model.Thread{Line: 13, Hunk: hunk}, 10)); got[1] != "+    if e…" {
		t.Errorf("cut: %q", got[1])
	}
	if codeLines(model.Thread{Line: 3}, 80) != nil {
		t.Error("lines without a hunk")
	}
	// The commented line is bold, the context is not.
	m := codeLines(model.Thread{Line: 13, Hunk: hunk}, 80)
	if !strings.Contains(m[3][0].style, sBold) || strings.Contains(m[0][0].style, sBold) {
		t.Errorf("styles: %q / %q", m[0][0].style, m[3][0].style)
	}
}

func TestExpandedThreadShowsCode(t *testing.T) {
	m, _ := newModel()
	s := withComments(snapshot())
	s.Items[0].Threads[1].Hunk = "@@ -1,2 +1,2 @@\n context\n+the commented line"
	m.SetSnapshot(s)
	keys(m, "v", "j", "e")
	body := listRows(m.View(100, 24))
	want := []string{"   │   a.go:3", "   │   @@ -1,2 +1,2 @@", "   │    context", "   │   +the commented line", "   │   me · "}
	for i, prefix := range want {
		if 3+i >= len(body) || !strings.HasPrefix(body[3+i], prefix) {
			t.Errorf("row %d: want prefix %q in\n%s", 3+i, prefix, strings.Join(body, "\n"))
		}
	}
	// The code is not a cursor stop: j goes to the first comment.
	keys(m, "j")
	if _, _, c := m.selectedComment(); c == nil || c.ID != "r1" {
		t.Errorf("j from the thread row: %+v", c)
	}
}

// TestScrollOff checks that a list keeps scrollOff rows of context below
// and above the selection while it scrolls, and none past its ends.
func TestScrollOff(t *testing.T) {
	m := &Model{top: map[string]int{}}
	groups := make([]int, 30) // one group: a header row, then 30 entries
	const rows = 10
	layout := func(sel int) []string {
		out, first, _ := m.groupedRows("k", groups, sel, 0, -1, rows,
			func(g, n int) line { return line{{"header", ""}} },
			func(i int) []line { return []line{{{fmt.Sprintf("e%d", i), ""}}} })
		var s []string
		for _, l := range out {
			s = append(s, l[0].text)
		}
		if s[first] != fmt.Sprintf("e%d", sel) {
			t.Fatalf("selection %d lands on %q", sel, s[first])
		}
		return s
	}
	// Going down, the selection stops scrollOff rows above the bottom.
	for sel := 0; sel < 20; sel++ {
		s := layout(sel)
		if want := fmt.Sprintf("e%d", sel+scrollOff); sel+scrollOff < 30 && !slices.Contains(s, want) {
			t.Fatalf("down at %d: %s not in view %v", sel, want, s)
		}
	}
	// Going back up, it keeps scrollOff rows above.
	for sel := 19; sel >= scrollOff; sel-- {
		if s, want := layout(sel), fmt.Sprintf("e%d", sel-scrollOff); !slices.Contains(s, want) {
			t.Fatalf("up at %d: %s not in view %v", sel, want, s)
		}
	}
	// At the end, the last entry sits on the last row.
	if s := layout(29); s[rows-1] != "e29" {
		t.Errorf("at the end: %v", s)
	}
}

// TestCenter checks that zz scrolls the cursor line to the middle of the
// list, that the list stays put afterwards, and that zz near an end
// stops at it.
func TestCenter(t *testing.T) {
	m := &Model{top: map[string]int{}}
	groups := make([]int, 30) // a header row, then 30 entries
	const rows = 11
	layout := func(sel int) []string {
		out, _, _ := m.groupedRows("k", groups, sel, 0, -1, rows,
			func(g, n int) line { return line{{"header", ""}} },
			func(i int) []line { return []line{{{fmt.Sprintf("e%d", i), ""}}} })
		var s []string
		for _, l := range out {
			s = append(s, l[0].text)
		}
		return s
	}
	for sel := 0; sel <= 12; sel++ { // scroll down: e12 is near the bottom
		layout(sel)
	}
	m.align = "z"
	if s := layout(12); s[(rows-1)/2] != "e12" {
		t.Fatalf("zz: %v", s)
	}
	if s := layout(12); s[(rows-1)/2] != "e12" {
		t.Errorf("the next frame moved the list: %v", s)
	}
	m.align = "z"
	if s := layout(1); s[0] != "header" {
		t.Errorf("zz at the top scrolled past it: %v", s)
	}
	m.align = "z"
	if s := layout(29); s[rows-1] != "e29" {
		t.Errorf("zz at the end scrolled past it: %v", s)
	}

	// zt and zb put the cursor line at the top or the bottom, with the
	// scroll margin around it.
	m.align = "t"
	if s := layout(15); s[scrollOff] != "e15" {
		t.Errorf("zt: %v", s)
	}
	m.align = "b"
	if s := layout(15); s[rows-1-scrollOff] != "e15" {
		t.Errorf("zb: %v", s)
	}
	m.align = "t"
	if s := layout(28); s[rows-1] != "e29" {
		t.Errorf("zt near the end scrolled past it: %v", s)
	}
	m.align = "b"
	if s := layout(1); s[0] != "header" {
		t.Errorf("zb near the top scrolled past it: %v", s)
	}
}

// TestZZKeys checks the zz, zt and zb key sequences, and that z then another key
// does nothing.
func TestZZKeys(t *testing.T) {
	m := NewModel(&fakeBackend{})
	keys(m, "z", "j")
	if m.align != "" || m.pendingZ {
		t.Errorf("z j: align %q, pending %v", m.align, m.pendingZ)
	}
	for _, k := range []string{"z", "t", "b"} {
		keys(m, "z", k)
		if m.align != k {
			t.Errorf("z%s: align %q", k, m.align)
		}
		m.align = ""
	}
}

func TestSubmitReview(t *testing.T) {
	m, be := newModel()
	s := snapshot()
	s.Items[0].Review = model.MyReview{Requested: true}
	m.SetSnapshot(s)
	panel := func() string { return strings.Join(m.View(100, 30), "\n") }

	// s opens the panel with the three verdicts; esc closes it.
	keys(m, "s")
	if m.mode != modeReview || !strings.Contains(panel(), "Review org/repo#123") ||
		!strings.Contains(panel(), "approve") || !strings.Contains(panel(), "request changes") {
		t.Fatalf("mode %v, panel:\n%s", m.mode, panel())
	}
	keys(m, kEsc)
	if m.mode != modeNormal || len(be.edited) != 0 {
		t.Fatalf("esc: mode %v, edited %v", m.mode, be.edited)
	}

	// x: request changes, with text from the editor, asked before sending.
	be.edits = []string{"Please add a test.\n"}
	keys(m, "s", "x")
	if m.mode != modeConfirm || m.confirmMsg != "Request changes on org/repo#123 (1 line)?" {
		t.Fatalf("mode %v, confirm %q", m.mode, m.confirmMsg)
	}
	keys(m, "n") // declined: the text stays as a draft
	be.edits = []string{"Please add a test."}
	keys(m, "s", "j", "j", kEnter) // j j: request changes, by the cursor
	if be.edited[len(be.edited)-1] != "Please add a test." {
		t.Errorf("draft not reopened: %q", be.edited)
	}
	keys(m, "y")
	last := be.sent[len(be.sent)-1]
	if last.Op != ipc.OpReview || last.Verdict != model.ReviewRequestChanges || last.Body != "Please add a test." || last.ID != s.Items[0].ID {
		t.Fatalf("sent %+v", last)
	}
	m.Done(last, "requested changes on org/repo#123", nil) // submitted: the draft goes

	// An empty comment review submits nothing; an empty approval asks.
	be.edits = []string{"  "}
	sent := len(be.sent)
	keys(m, "s", "c")
	if be.edited[len(be.edited)-1] != "" || m.mode != modeNormal || len(be.sent) != sent {
		t.Errorf("empty comment: editor got %q, mode %v", be.edited[len(be.edited)-1], m.mode)
	}
	be.edits = []string{""}
	keys(m, "s", "a")
	if m.confirmMsg != "Approve org/repo#123 without a comment?" {
		t.Fatalf("confirm %q", m.confirmMsg)
	}
	keys(m, "y")
	if last := be.sent[len(be.sent)-1]; last.Verdict != model.ReviewApprove || last.Body != "" {
		t.Errorf("sent %+v", last)
	}

	// A pending review is said to go with it.
	s.Items[0].Review.State = "pending"
	m.SetSnapshot(s)
	be.edits = []string{"LGTM"}
	keys(m, "s")
	if !strings.Contains(panel(), "pending review") {
		t.Errorf("no pending note:\n%s", panel())
	}
	keys(m, "a")
	if m.confirmMsg != "Approve org/repo#123 (1 line), with your pending review?" {
		t.Errorf("confirm %q", m.confirmMsg)
	}
	keys(m, "n")

	// On your own PR, only comments: a and x do nothing.
	s.Items[0].Review = model.MyReview{Own: true}
	m.SetSnapshot(s)
	keys(m, "s")
	if strings.Contains(panel(), "approve") || !strings.Contains(panel(), "You opened this PR") {
		t.Errorf("own PR panel:\n%s", panel())
	}
	edits := len(be.edited)
	keys(m, "a", "x")
	if m.mode != modeReview || len(be.edited) != edits {
		t.Errorf("a/x on your own PR: mode %v", m.mode)
	}
	be.edits = []string{"note to reviewers"}
	keys(m, kEnter)
	if m.confirmMsg != "Submit a review commenting on org/repo#123 (1 line)?" {
		t.Errorf("confirm %q", m.confirmMsg)
	}
}

func TestStaleDaemon(t *testing.T) {
	on := Options{Build: "new", Config: config.Config{AutoStart: true}}
	for _, tc := range []struct {
		opts Options
		d    model.DaemonInfo
		want bool
	}{
		{on, model.DaemonInfo{Build: "old", Auto: true}, true},
		{on, model.DaemonInfo{Build: "new", Auto: true}, false},                    // same build
		{on, model.DaemonInfo{Build: "old"}, false},                                // started by hand
		{on, model.DaemonInfo{Auto: true}, false},                                  // build unknown
		{on, model.DaemonInfo{}, false},                                            // older daemon, or the demo
		{Options{Build: "new"}, model.DaemonInfo{Build: "old", Auto: true}, false}, // auto-start off
		{Options{Config: config.Config{AutoStart: true}}, model.DaemonInfo{Build: "old", Auto: true}, false},
	} {
		if got := staleDaemon(tc.opts, &model.Snapshot{Daemon: tc.d}); got != tc.want {
			t.Errorf("%+v, %+v: %v, want %v", tc.opts, tc.d, got, tc.want)
		}
	}
}

// listModel is newModel on the PR list.
func listModel() (*Model, *fakeBackend) {
	m, be := newModel()
	m.inPR = false
	return m, be
}

func TestPRList(t *testing.T) {
	m, _ := listModel()
	s := snapshot()
	s.Items[1].Review = model.MyReview{Requested: true, State: "approved"}
	s.Items[1].PushedAt = now.Add(-5 * time.Hour)
	m.SetSnapshot(withComments(s))
	rows := m.View(100, 16)
	if strings.TrimSpace(rows[1]) != "PRs" {
		t.Errorf("breadcrumb = %q", rows[1])
	}
	hdr := rows[boxTop(rows)+1]
	for _, col := range []string{"PR", "Title", "Author", "CI", "Rev", "Last"} {
		if !strings.Contains(hdr, col) {
			t.Errorf("header lacks %q: %q", col, hdr)
		}
	}
	// Grouped by PR status, not CI; the first PR is selected.
	want := []string{" Open · 2", "› × repo#123 " + bellIcon, "  * repo#131", " Merged · 1", "  M infra#58"}
	body := listRows(rows)
	for i, prefix := range want {
		if i >= len(body) || !strings.HasPrefix(body[i], prefix) {
			t.Errorf("list row %d: want prefix %q in\n%s", i, prefix, strings.Join(body, "\n"))
		}
	}
	// #123: jobs per state, no review of yours, 2 new comments, pushed 52m
	// ago but commented 5m ago. #131: requested again after approving.
	if f := strings.Fields(body[1]); !slices.Contains(f, "Fix") || !slices.Contains(f, "jdoe") || !strings.Contains(body[1], "×1 *2 √1") ||
		f[len(f)-2] != "2" || f[len(f)-1] != "5m" {
		t.Errorf("#123 row = %q", body[1])
	}
	if !strings.Contains(body[2], "*1") || !strings.Contains(body[2], "?√") || !strings.HasSuffix(strings.TrimRight(body[2], " "), "5h") {
		t.Errorf("#131 row = %q", body[2])
	}
	if !strings.Contains(strings.Join(rows, "\n"), "   PR 1 of 3") {
		t.Errorf("no position line:\n%s", strings.Join(rows, "\n"))
	}
	if f := m.View(100, 16)[15]; !strings.Contains(f, "enter open") || !strings.Contains(f, "j/k move") {
		t.Errorf("footer = %q", f)
	}
	// Narrow: Last, then Rev, then Author give way; PR, Title and CI stay.
	for _, tc := range []struct {
		w          int
		shown, not []string
	}{
		{70, []string{"Author", "Rev"}, []string{"Last"}},
		{64, []string{"Author"}, []string{"Rev", "Last"}},
		{60, []string{"Title", "CI"}, []string{"Author", "Rev"}},
	} {
		hdr := m.View(tc.w, 16)[boxTop(rows)+1]
		for _, col := range tc.shown {
			if !strings.Contains(hdr, col) {
				t.Errorf("%d columns: header lacks %s: %q", tc.w, col, hdr)
			}
		}
		for _, col := range tc.not {
			if strings.Contains(hdr, col) {
				t.Errorf("%d columns: header has %s: %q", tc.w, col, hdr)
			}
		}
	}
}

func TestPRListKeys(t *testing.T) {
	m, be := listModel()
	s := snapshot()
	s.Items[1].URL = "https://github.com/org/repo/pull/131"
	m.SetSnapshot(s)
	// j moves along the list; enter opens the PR, esc comes back to it.
	keys(m, "j", kEnter)
	if !m.inPR || m.active != "pr:org/repo#131" {
		t.Fatalf("enter: in a PR %v, at %s", m.inPR, m.active)
	}
	if bc := m.View(100, 16)[1]; !strings.HasPrefix(bc, " PRs › org/repo#131") || !strings.Contains(bc, "2 of 3 · esc list") {
		t.Errorf("breadcrumb = %q", bc)
	}
	keys(m, "l") // next PR, in list order
	if m.active != "pr:acme/infra#58" || !m.inPR {
		t.Errorf("l: at %s", m.active)
	}
	keys(m, kEsc)
	if m.inPR || m.active != "pr:acme/infra#58" {
		t.Fatalf("esc: in a PR %v, at %s", m.inPR, m.active)
	}
	// J/K jump between groups (Open, then Merged); G and gg to the ends.
	keys(m, "g", "g", "J")
	if m.active != "pr:acme/infra#58" {
		t.Errorf("J: at %s", m.active)
	}
	keys(m, "K")
	if m.active != "pr:org/repo#123" {
		t.Errorf("K: at %s", m.active)
	}
	keys(m, "G")
	if m.active != "pr:acme/infra#58" {
		t.Errorf("G: at %s", m.active)
	}
	keys(m, "k")

	// Keys of a PR's view do nothing on the list.
	view := m.view
	keys(m, "v", "e", "b", "r", "h", "l", "Y")
	if m.view != view || len(be.sent) != 0 || len(be.copied) != 0 || m.inPR || m.active != "pr:org/repo#131" {
		t.Errorf("PR view keys acted on the list: view %v, sent %+v, copied %v, at %s", m.view, be.sent, be.copied, m.active)
	}
	// Keys about a PR as a whole act on the selected row.
	keys(m, "n", "o", "y")
	if len(be.sent) != 1 || be.sent[0].Op != ipc.OpAlerts || be.sent[0].ID != "pr:org/repo#131" {
		t.Errorf("n sent %+v", be.sent)
	}
	if !reflect.DeepEqual(be.opened, []string{"https://github.com/org/repo/pull/131"}) || !reflect.DeepEqual(be.copied, be.opened) {
		t.Errorf("o opened %v, y copied %v", be.opened, be.copied)
	}
	// On the list, R re-runs the failed CI of the selected PR.
	keys(m, "g", "g", "R", "y")
	if last := be.sent[len(be.sent)-1]; last.Op != ipc.OpRetest || last.ID != "pr:org/repo#123" {
		t.Errorf("R y sent %+v", last)
	}

	// / finds a PR by its title, author or branch.
	keys(m, "/", "s", "b", "d")
	if body := listRows(m.View(100, 16)); !strings.Contains(body[0], "1 of 3 PRs match") || !strings.HasPrefix(body[1], "› * repo#131") {
		t.Errorf("find rows:\n%s", strings.Join(body, "\n"))
	}
	keys(m, kEnter)
	if m.mode != modeNormal || m.inPR || m.active != "pr:org/repo#131" {
		t.Errorf("after find: mode %v, in a PR %v, at %s", m.mode, m.inPR, m.active)
	}
	keys(m, "q")
	if !m.Quit() {
		t.Error("q did not quit from the list")
	}
}

func TestPRListGroups(t *testing.T) {
	m, _ := listModel()
	s := snapshot()
	s.Items[1].MergeQueue = &model.MergeQueue{State: "queued", Position: 1}
	closed := s.Items[2]
	closed.ID, closed.Number, closed.Lifecycle = "pr:acme/infra#59", 59, model.LifeClosed
	s.Items = append(s.Items, closed)
	m.SetSnapshot(s)
	body := listRows(m.View(100, 16))
	want := []string{" Open · 1", "› × repo#123", " Queued · 1", "  Q repo#131", " Merged · 1", "  M infra#58", " Closed · 1", "  C infra#59"}
	for i, prefix := range want {
		if i >= len(body) || !strings.HasPrefix(body[i], prefix) {
			t.Errorf("list row %d: want prefix %q in\n%s", i, prefix, strings.Join(body, "\n"))
		}
	}
	// Each header has its color: the theme's, set at startup.
	m.Color = true
	for _, r := range m.View(100, 16) {
		if strings.Contains(r, "Merged") && !strings.Contains(r, sMagenta) {
			t.Errorf("Merged header not in its color: %q", r)
		}
	}
}

func TestPRListStartsAtTop(t *testing.T) {
	m := NewModel(&fakeBackend{})
	s := snapshot()
	s.Items[0], s.Items[2] = s.Items[2], s.Items[0] // merged PR first in the watchlist
	m.SetSnapshot(s)
	if m.active != "pr:org/repo#131" || m.inPR {
		t.Errorf("starts at %s (in a PR %v), want the top row, #131 first of the open PRs", m.active, m.inPR)
	}
}

func TestPRListEmptyAndNames(t *testing.T) {
	m, _ := listModel()
	m.SetSnapshot(&model.Snapshot{})
	if body := strings.Join(listRows(m.View(80, 12)), "\n"); !strings.Contains(body, "Nothing watched yet") {
		t.Errorf("empty list:\n%s", body)
	}
	keys(m, kEnter, "j", "n")
	if m.inPR {
		t.Error("enter on an empty list opened a PR")
	}
	// The owner shows only when two watched repositories share a name.
	items := []model.Item{{Repo: "a/x", Number: 1}, {Repo: "b/x", Number: 2}, {Repo: "a/y", Number: 3}}
	for i, want := range []string{"a/x#1", "b/x#2", "y#3"} {
		if got := prName(items[i], items); got != want {
			t.Errorf("prName(%s) = %q, want %q", items[i].Repo, got, want)
		}
	}
	for d, want := range map[time.Duration]string{-time.Minute: "now", 30 * time.Second: "now", 5 * time.Minute: "5m", 5 * time.Hour: "5h", 47 * time.Hour: "47h", 50 * time.Hour: "2d"} {
		if got := age(d); got != want {
			t.Errorf("age(%s) = %q, want %q", d, got, want)
		}
	}
}

func TestPRListSort(t *testing.T) {
	m, be := listModel()
	s := snapshot()
	// Three open PRs and a merged one: sorting stays inside the groups.
	extra := s.Items[1]
	extra.ID, extra.Number, extra.Title, extra.Author = "pr:org/repo#9", 9, "add docs", "Zed"
	s.Items[0].Author, s.Items[1].Author = "bob", "alice"
	s.Items = append(s.Items, extra) // watchlist: #123, #131, infra#58 (merged), #9
	m.SetSnapshot(s)
	names := func() string {
		var out []string
		for _, i := range m.order() {
			out = append(out, prName(m.items()[i], m.items()))
		}
		return strings.Join(out, " ")
	}
	if got := names(); got != "repo#123 repo#131 repo#9 infra#58" {
		t.Fatalf("watchlist order = %s", got)
	}
	// s opens the picker on the current order; enter on a field sorts by it.
	keys(m, "s")
	if m.mode != modeSort || !strings.Contains(strings.Join(m.View(100, 24), "\n"), "watchlist order") {
		t.Fatalf("s on the list: mode %v", m.mode)
	}
	for _, tc := range []struct {
		keys []string
		want string
	}{
		{[]string{"j", kEnter}, "repo#9 repo#123 repo#131 infra#58"},                // name: #9 before #123
		{[]string{"s", kEnter}, "repo#131 repo#123 repo#9 infra#58"},                // name again: descending
		{[]string{"s", "j", kEnter}, "repo#9 repo#123 repo#131 infra#58"},           // title, ignoring case: add, Fix, SBD
		{[]string{"s", "j", kEnter}, "repo#131 repo#123 repo#9 infra#58"},           // author: alice, bob, Zed
		{[]string{"s", "k", "k", "k", kEnter}, "repo#123 repo#131 repo#9 infra#58"}, // back to watchlist order
		{[]string{"s", kEnter}, "repo#9 repo#131 repo#123 infra#58"},                // watchlist, reversed
	} {
		keys(m, tc.keys...)
		if got := names(); got != tc.want || m.mode != modeNormal {
			t.Errorf("after %v: %s (mode %v), want %s", tc.keys, got, m.mode, tc.want)
		}
	}
	// The footer says how the list is sorted; esc closes the picker as is.
	if f := m.View(120, 16)[15]; !strings.Contains(f, "s sort (watchlist ↓)") {
		t.Errorf("footer = %q", f)
	}
	keys(m, "s", "j", kEsc)
	if m.sortField != "" || !m.sortDesc || m.mode != modeNormal {
		t.Errorf("esc changed the order: %q desc %v", m.sortField, m.sortDesc)
	}
	// h/l in a PR's view follow the sorted list.
	keys(m, "g", "g", kEnter, "l")
	if m.active != "pr:org/repo#131" {
		t.Errorf("l after sorting: at %s", m.active)
	}
	// In a PR's view, s still submits a review.
	keys(m, "s")
	if m.mode != modeReview || len(be.sent) != 0 {
		t.Errorf("s in a PR: mode %v", m.mode)
	}
}

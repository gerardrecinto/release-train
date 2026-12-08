package train

import (
	"strings"
	"testing"
	"time"
)

func ready() Release {
	return Release{
		Name: "r", Branch: "release/1", HeadCommit: "abcdef123456",
		Build:     Build{ID: "b1", Commit: "abcdef123456", TestsPassed: true, Signed: true},
		Approvals: Approvals{QA: true, Security: true, ReleaseManager: true},
	}
}

var t0 = time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

func TestReadyWhenEverythingIsGreen(t *testing.T) {
	res, err := Gate(ready(), t0)
	if err != nil || !res.Ready || len(res.Reasons) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestEachMissingPieceIsReportedTogether(t *testing.T) {
	r := ready()
	r.Build.TestsPassed, r.Build.Signed, r.Build.CriticalFindings = false, false, 2
	r.Approvals = Approvals{}
	r.OpenBlockers = 3
	res, _ := Gate(r, t0)
	if res.Ready || len(res.Reasons) != 7 {
		t.Fatalf("want 7 reasons at once, got %d: %v", len(res.Reasons), res.Reasons)
	}
}

func TestStaleBuildIsRejected(t *testing.T) {
	r := ready()
	r.HeadCommit = "ffffffff0000"
	res, _ := Gate(r, t0)
	if res.Ready || !strings.Contains(res.Reasons[0], "rebuild") {
		t.Fatalf("%+v", res)
	}
}

func TestFreezeBoundaries(t *testing.T) {
	r := ready()
	r.Freezes = []Freeze{{Start: "2026-12-08T10:00:00Z", End: "2026-12-08T12:00:00Z", Reason: "holiday"}}
	for _, c := range []struct {
		at   string
		held bool
	}{{"2026-12-08T09:59:59Z", false}, {"2026-12-08T10:00:00Z", true}, {"2026-12-08T11:59:59Z", true}, {"2026-12-08T12:00:00Z", false}} {
		now, _ := time.Parse(time.RFC3339, c.at)
		res, _ := Gate(r, now)
		if res.Ready == c.held {
			t.Errorf("%s: ready=%v, want held=%v", c.at, res.Ready, c.held)
		}
	}
}

func TestEmergencyOverridesFreezeButNotOtherGates(t *testing.T) {
	r := ready()
	r.Freezes = []Freeze{{Start: "2026-12-01T00:00:00Z", End: "2026-12-31T00:00:00Z", Reason: "holiday"}}
	r.Emergency = true
	if res, _ := Gate(r, t0); !res.Ready {
		t.Fatal("emergency should pass the freeze")
	}
	r.Build.Signed = false
	if res, _ := Gate(r, t0); res.Ready {
		t.Fatal("emergency must not skip signing")
	}
}

func TestBadFreezeDateIsAnErrorNotASilentPass(t *testing.T) {
	r := ready()
	r.Freezes = []Freeze{{Start: "tomorrow", End: "later"}}
	if _, err := Gate(r, t0); err == nil {
		t.Fatal("want an error")
	}
}

func ids(ps []CherryPick) string {
	var s []string
	for _, p := range ps {
		s = append(s, p.ID)
	}
	return strings.Join(s, ",")
}

func TestOrderPutsDependenciesFirstThenSeverity(t *testing.T) {
	picks := []CherryPick{
		{ID: "d", Severity: "P2"}, {ID: "a", Severity: "P0"},
		{ID: "c", Severity: "P1", Depends: []string{"b"}}, {ID: "b", Severity: "P3"},
	}
	got, _, err := Order(picks, false)
	// a is P0. d (P2) outranks b (P3). c (P1) must wait for b even though it is more severe.
	if err != nil || ids(got) != "a,d,b,c" {
		t.Fatalf("order %s, err %v", ids(got), err)
	}
}

func TestFreezeHoldsLowSeverity(t *testing.T) {
	picks := []CherryPick{{ID: "a", Severity: "P0"}, {ID: "b", Severity: "P1"}, {ID: "c", Severity: "P2"}, {ID: "d", Severity: "P3"}}
	apply, held, err := Order(picks, true)
	if err != nil || ids(apply) != "a,b" || ids(held) != "c,d" {
		t.Fatalf("%s | %s | %v", ids(apply), ids(held), err)
	}
}

func TestCycleMissingDependencyAndBadSeverityAreErrors(t *testing.T) {
	cases := map[string][]CherryPick{
		"cycle":     {{ID: "a", Severity: "P0", Depends: []string{"b"}}, {ID: "b", Severity: "P0", Depends: []string{"a"}}},
		"missing":   {{ID: "a", Severity: "P0", Depends: []string{"zzz"}}},
		"severity":  {{ID: "a", Severity: "urgent"}},
		"duplicate": {{ID: "a", Severity: "P0"}, {ID: "a", Severity: "P1"}},
		"held dep":  {{ID: "a", Severity: "P1", Depends: []string{"b"}}, {ID: "b", Severity: "P3"}},
	}
	for name, picks := range cases {
		frozen := name == "held dep"
		if _, _, err := Order(picks, frozen); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestNotesGroupBySubjectVerb(t *testing.T) {
	got := Notes([]string{"Add pickup", "Fix crash", "fixes timeout", "Remove banner", "Update copy", " "})
	want := "Additions\n- Add pickup\n\nFixes\n- Fix crash\n- fixes timeout\n\nChanges\n- Update copy\n\nRemovals\n- Remove banner\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

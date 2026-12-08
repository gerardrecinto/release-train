// Package train decides whether a release candidate can be promoted, in what order late fixes
// (cherry-picks) go into a release branch, and what the release notes say.
package train

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

type Build struct {
	ID               string `json:"id"`
	Commit           string `json:"commit"`
	TestsPassed      bool   `json:"tests_passed"`
	Signed           bool   `json:"signed"`
	CriticalFindings int    `json:"critical_findings"`
}

type Approvals struct {
	QA             bool `json:"qa"`
	Security       bool `json:"security"`
	ReleaseManager bool `json:"release_manager"`
}

type Freeze struct {
	Start  string `json:"start"` // inclusive, RFC3339
	End    string `json:"end"`   // exclusive
	Reason string `json:"reason"`
}

type CherryPick struct {
	ID       string   `json:"id"`
	Severity string   `json:"severity"` // P0 most urgent to P3
	Depends  []string `json:"depends"`
	Subject  string   `json:"subject"`
}

type Release struct {
	Name         string       `json:"name"`
	Branch       string       `json:"branch"`
	HeadCommit   string       `json:"head_commit"`
	Build        Build        `json:"build"`
	Approvals    Approvals    `json:"approvals"`
	OpenBlockers int          `json:"open_blockers"`
	Freezes      []Freeze     `json:"freezes"`
	Emergency    bool         `json:"emergency"`
	CherryPicks  []CherryPick `json:"cherry_picks"`
	Commits      []string     `json:"commits"` // subjects since the last release
}

type Result struct {
	Ready   bool
	Reasons []string
}

// ActiveFreeze returns the freeze covering t, if any. Start is inclusive and End is exclusive, so a
// freeze that ends at 06:00 allows a promotion at 06:00.
func ActiveFreeze(freezes []Freeze, t time.Time) (*Freeze, error) {
	for i, f := range freezes {
		s, err := time.Parse(time.RFC3339, f.Start)
		if err != nil {
			return nil, fmt.Errorf("freeze %d start: %w", i, err)
		}
		e, err := time.Parse(time.RFC3339, f.End)
		if err != nil {
			return nil, fmt.Errorf("freeze %d end: %w", i, err)
		}
		if !t.Before(s) && t.Before(e) {
			return &freezes[i], nil
		}
	}
	return nil, nil
}

// Gate lists every reason a candidate cannot be promoted, not just the first, so one run is enough to
// know the whole to-do list.
func Gate(r Release, now time.Time) (Result, error) {
	var why []string
	if r.Build.Commit != r.HeadCommit {
		why = append(why, fmt.Sprintf("build %s is of %s but %s is at %s: rebuild", r.Build.ID, short(r.Build.Commit), r.Branch, short(r.HeadCommit)))
	}
	if !r.Build.TestsPassed {
		why = append(why, "tests have not passed on this build")
	}
	if !r.Build.Signed {
		why = append(why, "build is not signed")
	}
	if r.Build.CriticalFindings > 0 {
		why = append(why, fmt.Sprintf("%d critical security findings open", r.Build.CriticalFindings))
	}
	for _, a := range []struct {
		name string
		ok   bool
	}{{"QA", r.Approvals.QA}, {"Security", r.Approvals.Security}, {"Release manager", r.Approvals.ReleaseManager}} {
		if !a.ok {
			why = append(why, a.name+" approval missing")
		}
	}
	if r.OpenBlockers > 0 {
		why = append(why, fmt.Sprintf("%d open release blockers", r.OpenBlockers))
	}
	f, err := ActiveFreeze(r.Freezes, now)
	if err != nil {
		return Result{}, err
	}
	if f != nil && !r.Emergency {
		why = append(why, fmt.Sprintf("change freeze until %s (%s)", f.End, f.Reason))
	}
	return Result{Ready: len(why) == 0, Reasons: why}, nil
}

func short(c string) string {
	if len(c) > 8 {
		return c[:8]
	}
	return c
}

var sevRank = map[string]int{"P0": 0, "P1": 1, "P2": 2, "P3": 3}

// Order returns the cherry-picks in the order to apply them: dependencies first, and among the ones
// that are ready, the most severe first. During a freeze only P0 and P1 go in; the rest are held.
func Order(picks []CherryPick, frozen bool) (apply []CherryPick, held []CherryPick, err error) {
	byID := map[string]CherryPick{}
	for _, p := range picks {
		if _, ok := sevRank[p.Severity]; !ok {
			return nil, nil, fmt.Errorf("%s: severity must be P0 to P3, got %q", p.ID, p.Severity)
		}
		if _, dup := byID[p.ID]; dup {
			return nil, nil, fmt.Errorf("duplicate cherry-pick %s", p.ID)
		}
		byID[p.ID] = p
	}
	for _, p := range picks {
		for _, d := range p.Depends {
			if _, ok := byID[d]; !ok {
				return nil, nil, fmt.Errorf("%s depends on %s, which is not in the queue", p.ID, d)
			}
		}
	}
	allowed := func(p CherryPick) bool { return !frozen || sevRank[p.Severity] <= 1 }
	done := map[string]bool{}
	remaining := map[string]bool{}
	for _, p := range picks {
		if allowed(p) {
			remaining[p.ID] = true
		} else {
			held = append(held, p)
		}
	}
	for len(remaining) > 0 {
		var ready []CherryPick
		for id := range remaining {
			ok := true
			for _, d := range byID[id].Depends {
				if !done[d] {
					ok = false
				}
			}
			if ok {
				ready = append(ready, byID[id])
			}
		}
		if len(ready) == 0 {
			var stuck []string
			for id := range remaining {
				stuck = append(stuck, id)
			}
			sort.Strings(stuck)
			return nil, nil, fmt.Errorf("cannot order %s: a dependency cycle, or a dependency held by the freeze", strings.Join(stuck, ", "))
		}
		sort.Slice(ready, func(i, j int) bool {
			if sevRank[ready[i].Severity] != sevRank[ready[j].Severity] {
				return sevRank[ready[i].Severity] < sevRank[ready[j].Severity]
			}
			return ready[i].ID < ready[j].ID
		})
		next := ready[0]
		apply = append(apply, next)
		done[next.ID] = true
		delete(remaining, next.ID)
	}
	return apply, held, nil
}

// Notes groups commit subjects by their first word: Fix, Add, Remove, everything else.
func Notes(subjects []string) string {
	groups := map[string][]string{}
	for _, s := range subjects {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		head := strings.ToLower(strings.SplitN(s, " ", 2)[0])
		switch head {
		case "fix", "fixes", "fixed":
			groups["Fixes"] = append(groups["Fixes"], s)
		case "add", "adds", "added":
			groups["Additions"] = append(groups["Additions"], s)
		case "remove", "removes", "removed", "delete", "deleted":
			groups["Removals"] = append(groups["Removals"], s)
		default:
			groups["Changes"] = append(groups["Changes"], s)
		}
	}
	var b strings.Builder
	for _, title := range []string{"Additions", "Fixes", "Changes", "Removals"} {
		if len(groups[title]) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s\n", title)
		for _, s := range groups[title] {
			fmt.Fprintf(&b, "- %s\n", s)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

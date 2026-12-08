package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/gerardrecinto/release-train/internal/train"
)

func load(path string) (train.Release, error) {
	var r train.Release
	b, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: release-train gate|cherrypicks|notes release.json [--now RFC3339]")
		os.Exit(2)
	}
	cmd, path := os.Args[1], os.Args[2]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	nowFlag := fs.String("now", "", "time to evaluate at, RFC3339 (default: now)")
	fs.Parse(os.Args[3:])
	r, err := load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	now := time.Now().UTC()
	if *nowFlag != "" {
		if now, err = time.Parse(time.RFC3339, *nowFlag); err != nil {
			fmt.Fprintln(os.Stderr, "error: --now:", err)
			os.Exit(2)
		}
	}
	switch cmd {
	case "gate":
		res, err := train.Gate(r, now)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(2)
		}
		if res.Ready {
			fmt.Printf("READY  %s: build %s can be promoted\n", r.Name, r.Build.ID)
			return
		}
		fmt.Printf("HOLD   %s\n", r.Name)
		for _, w := range res.Reasons {
			fmt.Println("  -", w)
		}
		os.Exit(1)
	case "cherrypicks":
		f, err := train.ActiveFreeze(r.Freezes, now)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(2)
		}
		apply, held, err := train.Order(r.CherryPicks, f != nil && !r.Emergency)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(2)
		}
		for i, p := range apply {
			fmt.Printf("%d. %s  %s  %s\n", i+1, p.Severity, p.ID, p.Subject)
		}
		for _, p := range held {
			fmt.Printf("held by freeze: %s  %s  %s\n", p.Severity, p.ID, p.Subject)
		}
	case "notes":
		fmt.Print(train.Notes(r.Commits))
	default:
		fmt.Fprintln(os.Stderr, "unknown command", cmd)
		os.Exit(2)
	}
}

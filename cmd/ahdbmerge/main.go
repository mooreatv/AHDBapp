// Copyright 2026 MooreaTv moorea@ymail.com
// All Rights Reserved
//
// GPLv3 License (which means no commercial integration)
// ask if you need a different License

// ahdbmerge merges the AHDB (AuctionDB, WoW Forever edition) price history of all the WoW accounts of a game
// install, so each account's characters see the prices any of them scanned. Run it with the game closed:
//
//	ahdbmerge "C:\Program Files (x86)\World of Warcraft\_forever_\WTF"
//
// Every Account\*\SavedVariables\AuctionDB.lua gets the merged price history (only that part of the file is
// rewritten, the previous file is kept as AuctionDB.lua.bak).
//
// Between computers: keep "ahdbmerge -serve <WTF>" running on one (the hub), and "ahdbmerge -sync <hub> <WTF>" on the
// others; or, game closed, "ahdbmerge -sync <hub> -once <WTF>" syncs once. Each side confirms the other the first
// time.
package main

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"fortio.org/cli"
	"fortio.org/log"
)

const savedName = "AuctionDBForeverSaved"

var (
	force     = flag.Bool("force", false, "merge even when WoW seems to be running (it would overwrite the files on exit)")
	dryRun    = flag.Bool("n", false, "only show what would be merged, don't write anything")
	serveFlag = flag.Bool("serve", false, "keep running, as the hub your other computers -sync with")
	syncAddr  = flag.String("sync", "", "keep running, in sync with the hub (`computer` name or address running "+
		"ahdbmerge -serve)")
	once     = flag.Bool("once", false, "with -sync: sync once (game closed) and exit")
	port     = flag.Int("port", defaultPort, "network port for -serve and -sync")
	dropFlag = flag.String("drop", "", "remove the price history of these auction houses from the files and never merge "+
		"or sync it again, comma separated: a `ruleset` for all its houses (na-forever-pvp) or one house "+
		"(\"na-forever-pvp Horde\")")
	// logs the price history counts (not in -serve).
	logCounts = true
	now       = func() int64 { return time.Now().Unix() }
)

type savedFile struct {
	path    string
	text    string
	houses  Houses
	legacy  Houses    // from before the rulesets (see splitLegacy), kept as is in this file
	dropped []string  // houses removed (-drop)
	rest    constants // of the file without the houses (see fit)
	start   int       // byte span of the houses table in text
	end     int
}

func findFiles(dir string) []string {
	for _, d := range []string{dir, filepath.Join(dir, "WTF")} {
		files, _ := filepath.Glob(filepath.Join(d, "Account", "*", "SavedVariables", "AuctionDB.lua"))
		if len(files) > 0 {
			return files
		}
	}
	return nil
}

// WoW game clients: Wow.exe (retail), WowB.exe (beta, WoW Forever), WowT.exe (PTR), WowClassic.exe... but not
// other programs starting with Wow (WowUp...). Windows tasklist CSV lines ("Wow.exe",...), or on Linux the process
// names (ps -eo comm=) Wine/Proton give the game: its exe name.
var wowExe = regexp.MustCompile(`(?i)^"?(wow(classic)?[bt]?(-64)?\.exe)("|$)`)

// On macOS (ps -axo comm= paths): .../MacOS/World of Warcraft, World of Warcraft Classic...
var wowMac = regexp.MustCompile(`/(World of Warcraft[^/]*)$`)

// wowRunning returns the name of a running WoW client, "" if none.
func wowRunning() string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out []byte
	var err error
	re := wowExe
	switch runtime.GOOS {
	case "windows":
		out, err = exec.CommandContext(ctx, "tasklist", "/FO", "CSV", "/NH").Output()
	case "darwin":
		out, err = exec.CommandContext(ctx, "ps", "-axo", "comm=").Output()
		re = wowMac
	default:
		out, err = exec.CommandContext(ctx, "ps", "-eo", "comm=").Output()
	}
	if err != nil {
		log.Warnf("Can't list processes: %v", err)
		return ""
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if m := re.FindStringSubmatch(strings.TrimRight(line, "\r")); m != nil {
			return m[1]
		}
	}
	return ""
}

func readFile(path string) (*savedFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &savedFile{path: path, text: string(b)}
	t, err := ParseAssignment(f.text, savedName)
	if err != nil {
		return nil, err
	}
	e := t.Get("houses")
	f.rest = constants{}
	f.rest.str(savedName)
	f.rest.walk(t, e)
	if e == nil {
		return f, nil // never scanned
	}
	ht, ok := e.Val.(*Table)
	if !ok {
		return f, nil
	}
	hs, err := ReadHouses(ht)
	f.houses, f.legacy = splitLegacy(hs)
	f.dropped = f.houses.withoutDropped()
	f.start, f.end = e.Start, e.End
	return f, err
}

// detail logs what -serve only shows with -loglevel debug.
func detailf(format string, args ...any) {
	if logCounts {
		log.Infof(format, args...)
	} else {
		log.Debugf(format, args...)
	}
}

func logHouses(what string, hs Houses) {
	for _, name := range slices.Sorted(maps.Keys(hs)) {
		items, recent, daily, scans := hs[name].Counts()
		detailf("%s: %s AH: %d items, %d recent scan prices, %d daily, %d scans", what, name, items, recent, daily, scans)
	}
}

// loadLocal reads the files with price history under dir, and returns them with their merged history.
func loadLocal(dir string) ([]*savedFile, Houses, error) {
	paths := findFiles(dir)
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("no Account\\*\\SavedVariables\\AuctionDB.lua under %s", dir)
	}
	merged := Houses{}
	var files []*savedFile
	for _, p := range paths {
		f, err := readFile(p)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", p, err)
		}
		if f.houses == nil {
			detailf("%s: no price history, skipped", p)
			continue
		}
		logHouses(p, f.houses)
		if len(f.legacy) > 0 {
			detailf("%s: %s AH price history from before AHDB saved it per ruleset: not merged, left as is until a "+
				"character of that account logs in with AHDB v2.7.0 or later", p,
				strings.Join(slices.Sorted(maps.Keys(f.legacy)), ", "))
		}
		merged.Merge(f.houses)
		files = append(files, f)
	}
	merged.Compact(now())
	return files, merged, nil
}

// writeLocal writes the merged history in the files that don't have it yet.
func writeLocal(files []*savedFile, merged Houses, dry bool) {
	logHouses("Merged", merged)
	for _, f := range files {
		nl := "\n"
		if strings.Contains(f.text, "\r\n") {
			nl = "\r\n"
		}
		rest := maps.Clone(f.rest)
		rest.addHouses(f.legacy)
		hs, total, left := fit(rest, merged)
		if left > 0 {
			log.Warnf("%s: would have %d constants with all the price history (WoW can't load more than %d): the "+
				"history of the %d items last seen the longest ago left out", f.path, total, constantLimit, left)
		}
		if f.houses.Lua(nl) == hs.Lua(nl) && len(f.dropped) == 0 {
			detailf("%s: already up to date", f.path)
			continue
		}
		text := f.text[:f.start] + hs.with(f.legacy).Lua(nl) + f.text[f.end:]
		added := f.houses.Added(hs, now())
		if len(f.dropped) > 0 {
			d := strings.Join(f.dropped, ", ") + " AH removed (-drop)"
			if added == "" {
				added = d
			} else {
				added += "; " + d
			}
		}
		pre := f.houses.PreLaunch()
		switch {
		case added == "" && pre > 0:
			added = fmt.Sprintf("%d prices and scans from before the launch removed", pre)
		case added == "":
			added = "scans of older days rolled into daily prices"
		case pre > 0:
			added += fmt.Sprintf("; %d prices and scans from before the launch removed", pre)
		}
		if dry {
			log.Infof("%s: would be updated: %s", f.path, added)
			continue
		}
		//nolint:gosec // same permissions as the game's own saved variables
		if err := os.WriteFile(f.path+".bak", []byte(f.text), 0o644); err != nil {
			log.Errf("Backup of %s: %v, not updated", f.path, err)
			continue
		}
		//nolint:gosec // same permissions as the game's own saved variables
		if err := os.WriteFile(f.path, []byte(text), 0o644); err != nil {
			log.Errf("Writing %s: %v", f.path, err)
			continue
		}
		log.Infof("%s: updated: %s (backup of the previous one: %s.bak)", f.path, added, filepath.Base(f.path))
	}
}

func main() {
	cli.ArgsHelp = "<WoW WTF folder, or the game folder containing it>"
	cli.MinArgs = 1
	cli.Main()
	dir := flag.Arg(0)
	for d := range strings.SplitSeq(*dropFlag, ",") {
		if d = strings.TrimSpace(d); d != "" {
			dropList = append(dropList, d)
		}
	}
	if abs, err := filepath.Abs(dir); err == nil && strings.Contains(strings.ToLower(abs), "_forever_") {
		launch = foreverLaunch
		forever = true
	}
	if *once && (*syncAddr == "" || *serveFlag) {
		log.Fatalf("-once goes with -sync, without -serve")
	}
	if *serveFlag || *syncAddr != "" {
		syncMain(dir)
		return
	}
	checkWow()
	files, merged, err := loadLocal(dir)
	if err != nil {
		log.Fatalf("%v", err)
	}
	if len(files) == 0 {
		log.Infof("Nothing to merge: no file with price history")
		return
	}
	writeLocal(files, merged, *dryRun)
}

// syncMain runs -serve, -sync, or -sync -once.
func syncMain(dir string) {
	id, err := loadIdentity()
	if err != nil {
		log.Fatalf("Key for syncing: %v", err)
	}
	if !*once {
		if len(findFiles(dir)) == 0 {
			log.Fatalf("No Account\\*\\SavedVariables\\AuctionDB.lua under %s", dir)
		}
		logCounts = false
		newServer(id, dir, *syncAddr, *port).run(*serveFlag)
		return
	}
	checkWow()
	files, merged, err := loadLocal(dir)
	if err != nil {
		log.Fatalf("%v", err)
	}
	other, rem, _, err := syncWith(id, withPort(*syncAddr), merged, "")
	if err != nil {
		log.Fatalf("Sync with %s: %v", *syncAddr, err)
	}
	logHouses(rem.name, other)
	merged.Merge(other)
	merged.Compact(now())
	writeLocal(files, merged, *dryRun)
}

func checkWow() {
	if exe := wowRunning(); exe != "" && !*dryRun && !*force {
		log.Fatalf("WoW is running (%s): close the game first (it saves its own copy of the files on exit), or -force",
			exe)
	}
}

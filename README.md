# AHDBapp
The out of game parser, processor, uploader for AHDB wow addon

WIP, works with https://github.com/mooreatv/AuctionDB

Already includes a pretty cool
- [lua2json.sh](lua2json.sh) Lua (tables/WoW saved variables) to JSON converter
- [lua2json golang package](lua2json/) Golang version of the sed+awk script hack


## Merging price history between your WoW accounts and computers (WoW Forever)

`ahdbmerge` gives every WoW account of a game install the AHDB price history all of them scanned (saved data is per
account).

### Install

Download it for Windows, macOS or Linux from the [releases page](https://github.com/mooreatv/AHDBapp/releases/latest)
(the `ahdbmerge_..._windows_amd64.zip` on most Windows PCs, `darwin_arm64` on Apple Silicon Macs), or with Go:

```
go install github.com/mooreatv/AHDBapp/cmd/ahdbmerge@latest
```

`ahdbmerge version` shows the version you have.

### Use

With the game closed:

```
ahdbmerge "C:\Program Files (x86)\World of Warcraft\_forever_\WTF"
```

Only the price history part of each `Account\*\SavedVariables\AuctionDB.lua` is rewritten; the previous file is kept
as `AuctionDB.lua.bak`. `-n` shows what would be merged without writing. While playing, AHDB can also ask your
other accounts' characters for prices directly (`/ahdb trust`).

Like AHDB, `ahdbmerge` keeps each auction house's last 30 scans (whole days, up to 7 days) and rolls older ones into
one price per day, kept 180 days. Update it when you update AHDB: an older one keeps fewer single scans, but loses
nothing. In a `_forever_` folder, prices from before November 1, 2026 (the stress test before the WoW Forever launch) are
removed.

WoW Forever's auction houses are per region, ruleset (Normal, PvP, RP, RP-PvP, Hardcore) and faction, and so is the
price history since AHDB v2.7.0 (`na-forever-rp Alliance`...): prices of different rulesets are never merged. The
history saved before that, all rulesets together, isn't merged anymore: it stays in its account's file until a
character of that account logs in with AHDB v2.7.0 or later, which moves it to that character's ruleset. Update AHDB
and `ahdbmerge` on all your computers together: an older `ahdbmerge` refuses to sync the new history.

AHDB v2.8.0 and later also keep the prices of each suffix of random suffix gear ("of the Monkey"...), merged like the
rest by `ahdbmerge` v0.4.0 and later. Older versions drop them from the files they write; a newer one still syncs
with them, without the prices per suffix (which stay on the computers that have them): update everywhere to share
them.

WoW can't load a saved variables file with more than 262143 distinct strings and numbers: AHDB would start empty and
lose its data. When the merged history would bring a file over 250000, `ahdbmerge` leaves out of that file the history
of the items seen the longest ago (suffix variants first), like AHDB does with its own data.

`-drop` removes the price history of auction houses you don't play on (one you only scanned to try it, for instance)
and never merges or syncs it again: `-drop na-forever-pvp` for all the houses of a ruleset, `-drop "na-forever-pvp
Horde"` for one, comma separated for several. Use it on all your computers: the others send it back to one that
doesn't.

### Between your computers

Keep `ahdbmerge` running on each computer. On one of them, the hub (allow it through the Windows firewall when
asked):

```
ahdbmerge -serve "C:\Program Files (x86)\World of Warcraft\_forever_\WTF"
```

and on the other(s), with the hub's name or IP address:

```
ahdbmerge -sync HUB "C:\Program Files (x86)\World of Warcraft\_forever_\WTF"
```

The others send the hub what's new as soon as WoW saves their files (logout, `/reload`, exit), and check every 15
seconds whether the hub got something new (from its own game or another computer). The hub never connects to them, so
they can be off or asleep. Each computer's files get the price history of all the accounts of all the computers,
while its game is closed (WoW would overwrite them on exit), else when it exits. So: close the game on one computer,
start it on another, prices are there.

`ahdbmerge -sync HUB -once <WTF>` (game closed) syncs once and exits.

The first time, each side asks to allow the other one, showing both keys so you can check they match (do it in a
terminal on both). Allowed computers are remembered in `%AppData%\ahdbmerge\trusted.json`
(`~/Library/Application Support/ahdbmerge/trusted.json` on macOS; remove one to forget it). `-port` changes the port
(8642).

## Getting started

ahdb.go now reads lua and writes to a MySql DB directly (needed schema is in schema.sql)

Environment variables to control the access to the DB:
- optional `MYSQL_USER` (defaults to root)
- `MYSQL_PASSWORD`
- optional `MYSQL_CONNECTION_INFO` (defaults to tcp to 3306)

You need:
- golang https://golang.org/dl/ (on windows you may still need to get git (https://git-scm.com/downloads)
- then type `go install github.com/mooreatv/AHDBapp@latest` it will download and build and install the binary in ~/go/bin
- then
  - On windows `go\bin\AHDBapp.exe < "c:\Program Files (x86)\World of Warcraft\_classic_era_\WTF\Account\YOURACCOUNT\SavedVariables\AuctionDB.lua"`
  - On unix/mac `~/go/bin/AHDBapp < ...path_to_.../SavedVariables/AuctionDB.lua`

### old instructions
You used to need/do
- golang https://golang.org/dl/
- then type `go get github.com/mooreatv/AHDBapp` it will download the source into `~/go/src/github/mooreatv/AHDBapp` (and build the binary in ~/go/bin)
- then
  - On windows `go\bin\AHDBapp.exe < "c:\Program Files (x86)\World of Warcraft\_classic_\WTF\Account\YOURACCOUNT\SavedVariables\AuctionDB.lua" > data.csv`
  - On unix/mac `~/go/bin/AHDBapp < ...path_to_.../SavedVariables/AuctionDB.lua > data.csv`

### even older instructions
You used to need
- bash and some basic unix utilities; easiest way to get those is through git bash that comes with https://git-scm.com/downloads
- golang https://golang.org/dl/
- `go get github.com/mooreatv/AHDBapp` it will download into `~/go/src/github/mooreatv/AHDBapp`
- ./ahdbSavedVars2Json.sh YOURWOWACCOUNT
- go run ahdb.go < auctiondb.json > auctiondb.csv

But now you just need golang as `go run ahdb.go` can process the saved variables directly as above

# Grafovka

A web interface for an outdoor game: teams conquer nodes of a graph on a real map by scanning QR or Aztec codes.
It replaces swordmap. The backend is in Go, the data are in PostgreSQL, and the pages (in Czech) are plain
HTML and JavaScript without a build step. Everything is in one binary.

[specs.md](specs.md) describes everything it does and how it works inside.

## Running

1. `cp config.example.json config.json` and fill it in, see below.
2. Optionally `cp game.example.json game.json` to try it with a small map. Without it the game is empty, and
   everything can be set up on the admin page.
3. Check `rules.md`. The rules there are general; a game with its own rules can have its own branch, see
   [Variants](#variants).
4. Start it with Docker Compose, which also starts the database:

   ```bash
   docker compose up -d --build
   ```

   or directly, with your own PostgreSQL:

   ```bash
   docker run -d --name grafovka-db -p 127.0.0.1:5432:5432 -v grafovka-db:/var/lib/postgresql \
     -e POSTGRES_USER=grafovka -e POSTGRES_HOST_AUTH_METHOD=trust postgres:18
   go run .
   ```

The files are read from the working directory, and tables are created automatically. Only one instance
can use a database, a second one refuses to start.

**HTTPS is necessary** for anything but `localhost`: without it browsers do not allow the camera, the location
or the label printer. Put the application behind a reverse proxy. With Caddy this is enough:

```
game.example.com {
	reverse_proxy localhost:8000
}
```

## Files

| File | Content |
|---|---|
| `config.json` | the whole configuration of the application; contains secrets, not in git |
| `game.json` | settings of the game: start, duration, teams with passwords, nodes, edges; written by the admin page, not in git |
| `rules.md` | text of the rules page (headings, lists, `**bold**`) |
| `backups/` | automatic backups, see below; contain messages and passwords of teams, not in git |

`config.json`:

| Key | Meaning |
|---|---|
| `listen` | address of the server, like `:8000` |
| `base_url` | public address, which is printed in the codes on labels |
| `database_url` | host is `db` in Docker Compose, `localhost` otherwise |
| `admin_password` | for `/admin`, at least 8 characters |
| `secret` | signs node codes and logins; **changing it invalidates printed labels** |
| `feedback_url` | optional link on the front page |
| `code_type` | codes printed on labels: `qr` (default) or `aztec`, see [Labels](#labels) |

Restart the application after changing any of `config.json` and `game.json` by hand. Pauses of the game are in
`game.json` too, as `pauses`, and the optional area for players as `"play_area": [[lat, lon], ...]`.

## During the game

- **Check before the game** is in the admin section Příprava, which shows the number of problems: missing bases, unreachable nodes, similar colors,
  an old log, an address without HTTPS and so on. It only warns.
- **Pause** stops the game time: sieges, points and the end of the game wait, and scans are refused.
- **Messages**: a room for everybody, and one for each team with the organizers. What organizers write to everybody
  pops up on the map.
- **Passwords of teams** are set by the admin in the form of a team. A phone needs it once, then a cookie remembers it.
  Scanning for a team and its room of messages need it. Changing the password logs the whole team out. Anyone can
  join a team without a password. The points and the map are public in any case.
- **Observers** do not choose a team. They see the map, points and messages for everybody, but cannot scan or write.
- **Big screen** for a projector is at `/screen`. It shows only what players can see.
- **Log**: the admin sees every scan with the nickname and the distance of the phone from the node, and those over
  10 m are marked. It is a hint, not a proof: GPS in a phone is often off by more than that, which is why its
  accuracy is next to it. The position itself is not stored. Players do not see any of this.
- **Deleting a scan**: the game is computed again as if the scan had never happened, and the admin sees the effect
  first. Later scans of nodes which the team could not have reached are deleted too. Scans which were refused at
  that time cannot come back, as they are not in the log.
- **Lost signal**: the phone keeps the scan and sends it when it can, for at most 5 minutes. What counts is when it
  reaches the server.
- **Archive**: a finished game is moved to the archive with its settings and messages, and the log is empty for the
  next one. Archived games can be chosen on the statistics page. Messages are kept only in the database.
- **Deleting a game** without the archive, for example after testing, clears the log and messages too. Teams, the
  map and the schedule stay. A backup is made first.

## Backups

Every minute, if anything has changed, the settings, the log and messages are saved to `backups/`, and also before
deleting a scan or a game and before archiving. The last 500 are kept. The admin page shows the time of the last one, or that
it failed. The archive is not in them, so back up the database too if you care about old games.

To return to a backup, stop the application and run

```bash
./grafovka -restore backups/backup-20261223-120000.000.json
docker compose run --rm app -restore backups/backup-20261223-120000.000.json   # with Docker Compose
```

The current game is backed up first. The time in the names is UTC. The game time does not stop while the application
is down.

## Rules as implemented

- Scanning a node starts a siege. After a minute the node is conquered, for 5 points.
- Every whole minute of holding a node is 1 point, also during a siege by someone else and when the node is
  cut off from the base.
- A team which reconquers a node gets one point for each whole minute since it lost it, at most 5.
- When another team scans a besieged node, the siege ends. That team starts its own one, unless it holds the node.
- A team can conquer and defend only nodes connected with its base through its own nodes. A siege
  is cancelled when the attacker loses the connection.
- Bases cannot be conquered. Scanning one's own base revives the player. Revivals are counted in the statistics,
  but do not affect the game. After the scan the player is asked which team killed
  them, within 10 minutes. The statistics show kills made by each team from these answers, and how many times its
  players were revived.
- All times are in the game time, which does not include pauses.
- At the end each team gets 10 points for every node it has, except for its base. Unfinished sieges do not count.

The numbers are constants in `engine.go`.

## How it works

- `engine.go`: `Replay` computes owners, points and history from the event log. It is the only place with the
  rules, and has no side effects. An event is an accepted scan, including revivals; refused scans
  are not in the log.
  A siege cancelled for a lost connection is an event with `team_id` 0. It is written during the game rather than
  computed later, so that editing `game.json` by hand does not change the past.
- `app.go`: the running game. It keeps the settings and the log in memory, recomputes the state every second and
  after each scan, and hands it to all clients.
- `web.go`: pages, API and the stream of states (Server-Sent Events).
- `chat.go`: messages. `history.go`: the log for the admin, deleting of scans and the archive. `backup.go`: backups.
  `check.go`: the check before the game.
- `store.go`: tables `team`, `node`, `event`, `message` and `archive`. `game.json` is the source of the settings and the tables are its
  copy, with current points and owners added.
- `game.go`, `config.go`: the two JSON files and their validation.
- `web/`: the pages. `graph.js` draws the map, `chart.js` the graph of points, `label.js` prints labels,
  `scans.js` sends scans and repeats them, `messages.js` is common for all pages with messages.
  `web/vendor` has third-party libraries, with their licenses.

The admin can hide the scores from players. The server then does not send them points, statistics nor the log,
but they still see the map with owners and sieges. It is `hide_scores` in `game.json`.

Changing the schedule never deletes anything: events outside of the game time are just ignored. The log is
cleared only by archiving or deleting the game. While the game is running or the log is not empty, the map is locked: nodes,
edges and bases of teams cannot be changed. Names and colors of teams, the schedule and the visibility of scores can.

## Labels

A code has three digits of the node id and three hexadecimal digits of a hash of the name, e.g. `016279`.
**Renaming a node changes its code**, so it needs a new label.

With `"code_type": "aztec"` the labels have Aztec codes instead of QR codes. Their squares are larger and they need no
white border, so they are easier to read from a distance. On the other hand, the camera application of a phone may not
know them, and then players have to scan in the application, which needs HTTPS. Try it with a few phones first. The
application always reads both types, so labels printed before the change still work.

The admin page draws the labels in the browser and prints them on S1 Bluetooth printers (48 mm continuous paper).
It uses Web Serial, which can open paired classic Bluetooth printers in
[Chrome on a computer since version 117](https://developer.chrome.com/blog/serial-over-bluetooth). Pair the
printer in the system first. In other browsers download the label as PNG and print it in another way.

## Tests

```bash
go test -race ./...
```

## Variants

The branch `main` has the application and general rules in `rules.md`, which do not depend on the place, the address or the
length of the game. Fights there are about tearing bands off. Each local variant is a branch which changes only what is
different:

- the section **Souboje**, if it has another combat system,
- a section **Tato hra** after the introduction, with the length, the address, where the organizers are, and so on,
- texts about revivals in `app.go` and `web/map.html`, if they do not fit.

`SKS` is such a variant, with foam swords and lives. To make another one and to bring news from `main` to it later:

```bash
git switch -c NAME main
git switch NAME && git merge main
```

Changes for all variants belong to `main`. What is not in git (`config.json`, `game.json`) is not changed by switching
branches, so different games need different directories or backups.

## License

Copyright (C) 2026 the authors of Grafovka. It is free software under the
[GNU General Public License, version 3](LICENSE), and comes without any warranty.

It is based on the game and the rules of swordmap, which has the same license.

`web/aztec.js` follows the Aztec encoder of [ZXing](https://github.com/zxing/zxing) (Apache-2.0).
The letters in `web/logo.svg` and `web/favicon.svg` are outlines from DejaVu Sans.

The libraries and fonts in `web/vendor` have their own licenses: Leaflet (BSD-2-Clause), html5-qrcode (Apache-2.0),
qrcode-generator (MIT) and DejaVu fonts (Bitstream Vera). Their texts are in `web/vendor/licenses` or in the files
themselves. The map is from [OpenStreetMap](https://www.openstreetmap.org/copyright), © its contributors.

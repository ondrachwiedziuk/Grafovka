# Grafovka: specification

This describes what Grafovka does, how the code does it, and what users see. How to install, configure and run it is in
`README.md`. The rules for players are in `rules.md`: general ones in the branch `main`, and those of local variants in
their branches.

1. [Overview](#1-overview)
2. [Rules of the game](#2-rules-of-the-game)
3. [Architecture](#3-architecture)
4. [Data](#4-data)
5. [Player interface](#5-player-interface)
6. [Big screen](#6-big-screen)
7. [Admin interface](#7-admin-interface)
8. [Reliability and security](#8-reliability-and-security)
9. [Known limits](#9-known-limits)
10. [Source files](#10-source-files)

## 1. Overview

Grafovka is a web interface for an outdoor game of several teams. Nodes on a real map are connected by edges. Each node
has a label with a QR or Aztec code, and players conquer a node by scanning its label. Teams collect points for conquering and
holding nodes.

| Who | Uses | Access |
|---|---|---|
| Player | team selection, map with scanning, messages, statistics, rules | password of the team, if it has one |
| Organizer (admin) | everything at `/admin`: running the game, messages, log, preparation | admin password |
| Observer | map, messages for everybody, statistics, rules; only for watching | none |
| Audience | big screen at `/screen` | none |

Three ideas explain most of the code:

- **Everything is computed from the event log.** The log says who scanned what and when. Owners, points, statistics and
  the timelapse are never stored as the truth; they are computed again whenever they are needed.
- **The server sends the state, clients only draw it.** Each open page gets the whole state every second.
- **There is one server process, which keeps the game in memory.** PostgreSQL and `game.json` are written on every
  change, so nothing is lost by a restart.

The interface is in Czech; the code and its documentation are in English.

## 2. Rules of the game

The numbers are constants at the top of `engine.go`.

### Conquering

- Scanning a node starts a **siege**. After **1 minute** the team conquers the node.
- A team may scan only a node **connected with its base**: a neighbour of the base, or of a node which the team holds and
  which is itself connected with the base in the same way. This applies to defending too.
- If another team scans a besieged node, the siege ends. That team starts its own siege, unless it holds the node; then
  it has just **defended** it.
- If the attacker **loses the connection** with its base during the siege, the siege is cancelled.
- **Bases** cannot be conquered.

### Points

| For | Points |
|---|---|
| conquering a node | 5 |
| conquering a node which the team has lost before | 1 for each whole minute since it lost it, at most 5 |
| each whole minute of holding a node | 1, also when it is besieged or cut off from the base |
| each node held at the end, except for the base | 10 |

A siege which is not finished when the game ends does not count.

### Revivals and kills

Players fight with foam swords and have 3 lives; `rules.md` says what is a hit. The application does not count lives.
A player who loses the last one goes to their base and scans it. The application says that they are revived and asks
which team killed them. Revivals and kills are **only for statistics** and never affect points.

### Time

The game has a start and a duration. All rules use the **game time**, which does not include pauses.

| Phase | Meaning | Scans |
|---|---|---|
| `unset` | the start is not set | refused |
| `waiting` | before the start | refused |
| `running` | | accepted |
| `paused` | sieges, points and the end of the game wait | refused |
| `ended` | the duration is over, bonuses are added | refused |

## 3. Architecture

```
 phones, big screen, admin                    Go server (one process)                      storage

  page in plain JavaScript   -- scan, chat -->  App: settings, log, messages  -- write -->  PostgreSQL
                                                  |  in memory                              game.json
                             <-- state ------   Replay(settings, log, now)                  backups/*.json
                                 every second     = owners, sieges, points
```

- **Backend:** Go with one library outside of the standard one, the PostgreSQL driver `pgx`.
- **Frontend:** HTML, CSS and JavaScript modules, without a framework or a build step. The files are inside of the
  binary. Third-party libraries are stored in `web/vendor`: Leaflet (map), html5-qrcode (reading of codes) and
  qrcode-generator (making QR codes). Aztec codes are made by `web/aztec.js`.
- **Map tiles** come from OpenStreetMap directly to the browser.

### Computing the state

`Replay` in `engine.go` is a pure function: from the settings, the log and a time it returns the owner and the attacker of
each node, points of teams, and the history of changes, scores and revivals. It goes through the events of each node in
order, finishes sieges which lasted long enough, and adds points for holding.

The same function serves the live state, statistics, archived games and the preview of deleting a scan, so they cannot
disagree. It also makes corrections simple: after removing an event, everything is just computed again.

`Replay` does not check connections with bases. Those are checked **when they matter**, and the result is in the log:

- `canReach` searches the graph from the base when a scan arrives, and an unreachable node is refused.
- `lostSieges` finds sieges whose team lost the connection. The server then writes an event with team 0, which means
  "the siege was cancelled", with the exact time when the connection was lost.

### What happens after a scan

1. The phone sends the team, the code, the id of the scan, the nickname, and the location if it is known.
2. The server checks the cookie of the team, the code, the phase, and the connection with the base.
3. It writes the event to the database and to the memory. A refused scan leaves no trace in the log.
4. It computes the state and sends it to everyone at once; it does not wait for the next second.
5. The phone gets an answer in words, for example `Obléháte stanoviště Bouda. Za minutu je vaše!`

### Live updates

Pages listen to `/api/stream` (Server-Sent Events). A message has the phase, the remaining time, points, and the owner,
attacker and remaining seconds of the siege for each node. It also has **version numbers** of the settings, the log and
each room of messages. When a version changes, the page downloads that part again; otherwise it does not have to.

The server prepares two messages, for players and for the admin, and gives the same bytes to all of them. If scores are
hidden, points are not in the message for players at all.

A page which hears nothing for 5 seconds shows that it is offline and connects again. A page in the background closes its
connection, because without HTTP/2 a browser allows only 6 for one server and further tabs would not load.

### Concurrent changes

Two locks protect the memory. `writing` is held by whoever changes something, also while waiting for the database, so
changes happen one after another. `mu` is held only for a moment to read or replace data. A slow database therefore delays
scans, but not the live updates.

## 4. Data

| Place | Content | Written |
|---|---|---|
| `config.json` | listening address, public address, database, admin password, secret, link for feedback, type of codes on labels | by hand |
| `game.json` | start, duration, pauses, hidden scores, teams with passwords, nodes with edges, play area | by the admin page |
| `rules.md` | text of the rules page | by hand |
| PostgreSQL | log, messages, archive, and a copy of teams and nodes | by the server |
| `backups/` | snapshots of the current game | by the server |

### Tables

| Table | Content |
|---|---|
| `event` | `id`, `ts`, `team_id`, `node_id`; and `scan_id`, `player` (nickname), `distance` and `accuracy` in meters, `killer` |
| `team` | id, name, color, base and current points |
| `node` | id, name, coordinates, whether it is a base, neighbours, current owner |
| `message` | time, room, team and nickname of the author, text |
| `archive` | time, name, and a snapshot of the whole game as JSON |

`game.json` is the source of the settings. `team` and `node` are its copy with the computed points and owners, for anyone
who wants to read them from the database; the server does not read them back.

Tables are created and extended automatically at the start.

### Kinds of events

| Event | Meaning |
|---|---|
| a team and a node | a siege, an interrupted siege, or a defended node; which one follows from the previous events |
| a team and its own base | a revival; `killer` is the team chosen by the player, 0 if it is not known |
| team 0 and a node | the siege was cancelled, because the attacker lost the connection |

### Codes of nodes

A code has 6 characters: three digits of the id and three hexadecimal digits of a hash of the name, for example
`016279`. The hash is an HMAC with the secret from `config.json`, so codes cannot be computed from the names on the map.
The label has a QR or an Aztec code, by `code_type` in `config.json`; scanning in the page always reads both. It contains
the address `<public address>/c/<code>`. Renaming a node or changing the secret changes the code.

## 5. Player interface

It is made for a phone in portrait, in dark colors. The navigation is at the bottom: **Mapa, Zprávy, Statistiky, Pravidla,
Domů**. A red number at Zprávy shows unread messages.

### Domů: choosing a team (`/`)

- The logo: the name in capitals with a short line below (`logo.svg`).
- A field for the nickname, and a large button in the color of each team. A team with a password asks for it after the tap.
- The password is asked once. The server then sets a cookie valid for 30 days, which is checked with each scan and
  message. The case of letters and extra spaces do not matter.
- **Jen sledovat hru** opens the map without a team, as an observer. So does opening `/map` before choosing a team.
- The team and the nickname are remembered in the browser. The nickname is optional, but it is needed for messages.

### Mapa (`/map`)

From the top: a bar in the color of the team with its name and the remaining time, points of all teams, the map, running
sieges, and the buttons **Skenovat kód** and **Zadat kód**.

| On the map | Meaning |
|---|---|
| fill of a node | color of the owner, white if nobody has it |
| large node with a green outline | own base |
| large node with a red outline | base of another team |
| thick blinking outline | siege, in the color of the attacker |
| light violet polygon | the play area, where players should stay; only if it is set |
| colored edge | both ends belong to the same team |
| blue dot with a circle | position of the player and its accuracy |

- Tapping a node shows its name. After zooming in, all names are shown.
- **Sieges** are listed with the seconds left, the soonest first. Those of own nodes are light red.
- The time turns red in the last minute. During a pause, the map says `Hra je pozastavená`.
- Messages from organizers for everybody pop up over the map, and the phone vibrates.

**Observers** have the bar with `Pozorovatel` and see the same map, points, sieges and messages from organizers. They have no
buttons for scanning and are not asked for their location. The server refuses scans and messages without a team.

**Scanning** works in three ways with the same result: in the page, with the camera application of the phone (the code
opens the page, which sends the scan), or by typing the code. The answer appears over the map: blue for a new siege, green
for a defended node or a revival, grey for information, red for a refusal. If the player has no team yet, they choose one
first and the scan is sent afterwards.

**Lost signal.** Scans go through a queue in the browser (`scans.js`). If the server cannot be reached, the scan is sent
again every 3 seconds, also after reloading the page, for up to 5 minutes, and the page says that it is waiting. Each scan
has its own id, so the server recognizes one it already has. What counts is when the scan reaches the server.

**Location.** The phone sends its position if it is at most 15 seconds old, or shortly after the scan if it was not known
yet. The server computes the distance from the node and stores only that and the accuracy, not the position.

**Who killed you.** After a revival a dialog offers the other teams and `Nevím`. The player is already revived, whatever they
answer. The question survives a lost signal and closing of the page, for 10 minutes.

### Zprávy (`/chat`)

Two rooms: **Všichni** for all teams and organizers, meant for questions about the game, and **Můj tým** for the team and
organizers. Messages have the nickname, the team and the time; those of organizers have a star and a yellow outline.

Observers see only the messages for everybody, and cannot write.

A message has at most 500 characters, and a team can send 10 in 10 seconds. A page loads the last 100 of each room. Which
messages were read is remembered only in the browser.

### Statistiky (`/stats`)

- **Body během hry:** a line of points for each team. Touching the graph shows the values of all teams at that time.
- **Zabití během hry:** the same for kills, with a switch between `Kolik zabili` (from the answers of revived players) and
  `Kolikrát zemřeli` (revivals). Lines with equal values are drawn slightly apart. It also says how many revivals have
  no answer.
- **Timelapse:** the map at any time of the game, with a slider and playing at 30×, 60× or 180× speed. Both graphs show the
  chosen time.
- **Table** at the chosen time: points, nodes, kills and revivals of each team.
- **Export:** `event.json` with the log. Nicknames and distances are in it only for the admin.
- If there are archived games, a list at the top chooses which one to show.

The server sends the history once and the page computes the rest. During the game it is loaded again every 10 seconds.
If the admin hides the scores, this page shows only that they are hidden, for archived games too.

### Pravidla (`/rules`)

Shows `rules.md`: headings, lists, bold text and code.

## 6. Big screen

`/screen` is for a projector: the map with all names on the left; on the right the phase, a large clock, teams ordered by
points with the number of their nodes, running sieges, and the last message of organizers for everybody. It keeps the
display on where the browser can do it.

It always asks for the message for players, so hidden scores do not appear there even if the admin is logged in.

## 7. Admin interface

At `/admin`, with a password from `config.json`; the login lasts 7 days. The navigation separates what is needed during the
game from its preparation: **Hra, Zprávy, Záznam, Příprava, Domů**.

### Hra

Phase, points, sieges, and the buttons to **pause** the game, to **hide the scores** from players, and to open the big
screen. A failed backup is reported here.

- A pause is stored in `game.json` as a pair of times. Game time is computed by leaving these out.
- Hidden scores are not sent to players at all. They still see the map with owners and sieges.

### Zprávy

The rooms of all teams and the one for everybody, with numbers of unread messages. Organizers write as `Organizátoři` and
can delete any message.

### Záznam: the log

Every accepted scan and cancelled siege, the newest first: game time, node, team, what it did, nickname, and distance with the accuracy of GPS.
Those over **10 m** have ⚠, and the list can show only them. It is a hint, not a proof, as GPS in phones is often off
by more. A scan without a location says `bez polohy`.

**Deleting a scan.** Tapping an entry shows what would change without it: points, owners and sieges, and later scans which
would be deleted too, because the team could not have reached those nodes. After confirming, the log is changed as if the
scan had never happened: `withoutEvent` goes through the later events again, checks connections, and computes cancelled
sieges anew. Scans refused at that time cannot come back, as they were never stored.

### Příprava: preparation

It has four sections and opens the one which was used last. A yellow number shows how many problems the check found, until
the game starts.

**Obecné**

- **Kontrola před hrou** warns about: no start or one in the past; an old log; fewer than two teams; an empty map; hidden
  scores; an address without HTTPS; teams without a password or a base; bases without a neighbour to conquer; nodes which
  nobody can reach; repeated names; nodes closer than 10 m to each other; nodes outside the play area; similar colors. It never blocks anything.
- **Čas hry:** the start and the duration.
- **Nová hra a archiv:** export of the log; **archiving** the game under a name; **deleting** it without the archive; and the
  list of archived games. Both clear the log, messages and pauses. Teams, the map and the schedule stay.

**Týmy:** name, color, base and password of each team. A new team gets a generated password; an empty one lets anyone in.
Changing a password logs the whole team out.

**Mapa:** adding, moving, renaming and deleting nodes. The position can be typed, chosen by tapping the map, or taken from
the device. In the mode **Upravit hrany**, tapping two nodes adds or removes the edge between them.

**Herní oblast** next to it edits the play area, an optional polygon. Tapping the map adds a corner, tapping a corner
removes it, corners can be dragged, and dragging the middle of a side makes a new one (`web/area.js`). It is saved in
`game.json` as `play_area` and drawn under the edges on all maps. It only shows players where to stay; the application does
not watch whether they do.

The map is **locked** while the game is running or paused, and while there is anything in the log. Nodes, edges, bases
and the play area then cannot change, because the log would no longer fit them. Names, colors and passwords of teams can.

**Štítky:** a preview of the label of each node, with its name, the QR or Aztec code and the code for typing. Labels are drawn and
printed by the browser, one or all at once, on S1 Bluetooth printers through Web Serial, which works in Chrome on a
computer. Elsewhere the label can be downloaded as a PNG. They look the same as those of swordmap, which Grafovka replaces.

## 8. Reliability and security

- **Restart:** the state is loaded from `game.json` and the database. The game time does not stop while the server is
  down: sieges finish and points are counted for that time too.
- **Database outage:** updates go on, scans fail and the phones repeat them.
- **Writes** finish even if the phone disconnects. `game.json` is replaced at once, so a crash cannot leave half of it.
- **Backups:** the settings, log and messages are saved to `backups/` every minute if anything has changed, and before
  archiving or deleting anything from the log. The last 500 are kept. `./grafovka -restore FILE` returns to one.
- **One instance:** a lock in the database refuses a second server, which would have its own state in memory.
- **Load:** tested with 100 connected clients and 1000 scans sent 100 at once. The slowest took 41 ms.
- **Logins** are signed cookies, not readable by scripts. The server stores no sessions, and a changed password makes the
  old cookies invalid. Wrong passwords are slowed down.
- **Passwords of teams** are readable in `game.json`, backups and the archive, so that organizers can remind players.
  They are sent only to the admin.
- **Texts of users** are always inserted as text, never as HTML. Requests from other sites and foreign scripts are refused.
- **HTTPS** is needed for anything but `localhost`, otherwise browsers do not allow the camera, location and printing. It
  is provided by a proxy in front of the application.

`go test -race ./...` checks the rules, pauses, deleting of scans, access rights, hidden scores, repeated scans, the archive,
backups and failures of the database.

## 9. Known limits

- If a team loses the connection during a siege while the server is down, the siege is cancelled only when the server
  starts again. If the siege has finished by then, the team keeps the node.
- The nickname is not verified; anyone in the team can use any name.
- Kills depend on the honesty of players, and are missing if a player does not come back to the base.
- An answer about the killer cannot be corrected by the admin, only the whole revival can be deleted.
- The archive is only in the database, not in `backups/`.
- The map needs the internet for its background; nodes and edges are drawn without it.
- In a browser which is logged in as the admin, the pages for players show hidden scores. The big screen does not.
- Printing on a real printer and `docker-compose.yml` have not been tested yet.
- The camera application of some phones may not read Aztec codes. Scanning in the page does.

## 10. Source files

| File | Content |
|---|---|
| `main.go` | start, stop and the `-restore` command |
| `config.go`, `game.go` | the two JSON files, their validation, and game time |
| `engine.go` | the rules: `Replay`, `canReach`, `lostSieges`, `withoutEvent` |
| `app.go` | the running game: state in memory, scans, changes of settings, pause, lock of the map |
| `web.go` | pages, API, logins, live updates, statistics, export |
| `chat.go` | messages |
| `history.go` | log for the admin, distance, killers, deleting, archive |
| `check.go`, `backup.go` | check before the game; backups and restoring |
| `store.go` | database |
| `web/common.js` | shared by all pages: requests, live updates, navigation, points, sieges |
| `web/graph.js`, `web/chart.js` | the map; graphs in statistics |
| `web/area.js` | editing of the play area |
| `web/tilted.js` | reading of tilted Aztec codes, which the library for scanning cannot do |
| `web/scans.js`, `web/messages.js` | queue of scans; messages and unread numbers |
| `web/log.js` | log for the admin |
| `web/label.js`, `web/aztec.js` | drawing and printing of labels; making of Aztec codes |
| `web/index`, `map`, `chat`, `stats`, `rules`, `screen`, `admin` | one `.html` and one `.js` for each page |

### API

Everything is JSON. Errors have a message for the user: `{"error": "…"}`.

| Request | Purpose |
|---|---|
| `GET /api/stream` | live state; `?view=player` gives the one for players even to the admin |
| `GET /api/game`, `/api/stats`, `/api/export`, `/api/archive`, `/api/rules` | settings, history, log, list of archived games, rules; `?archive=ID` chooses an archived game for statistics and export |
| `POST /api/login` | password of a team |
| `POST /api/scan`, `/api/scan/location`, `/api/scan/killer` | a scan, and what is added to it later |
| `GET`, `POST /api/messages` | messages; `?team=ID` adds the room of the team |
| `/api/admin/…` | `login`, `game`, `schedule`, `scores`, `pause`, `teams`, `nodes`, `edges`, `area`, `messages`, `log`, `log/ID/effect`, `archive` |

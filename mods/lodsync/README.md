# wanderwelt lodsync (Versuch, Stufe 1 und 2)

Fabric-Client-Mod fuer Minecraft 26.2. Speist ferne Chunks aus einer **Quelle** ueber die
Distant-Horizons-API (Push, `overwriteChunkDataAsync`) in die LODs ein. Quelle ist entweder ein
lokaler Ordner mit Region-Dateien (Stufe 1) oder der HTTP-Dienst des Koordinators (Stufe 2).
Hintergrund, Protokoll und Messergebnisse stehen in der internen Entwurfsdokumentation.

- Reine Client-Mod (`environment: client`), Distant Horizons nur als `suggests`. Ohne DH oder ohne
  gueltige Quelle in der Konfiguration tut die Mod nichts.
- Eigene Implementierung; Chunksmith (GPL-3) war nur Ideenquelle, es wurde kein Code uebernommen.

## Konfiguration `config/wanderwelt-lodsync.json`

Lokaler Ordner:

```json
{ "quelle_typ": "ordner", "quelle": "C:/pfad/zur/welt-oder/region", "drosselung_ms": 12, "max_chunks": 2000 }
```

HTTP-Dienst des Koordinators:

```json
{
  "quelle_typ": "http",
  "url": "https://koordinator.example:8443",
  "token": "<Bearer-Token der Gruppe>",
  "intervall_s": 300,
  "drosselung_ms": 12,
  "max_chunks": 2000
}
```

- `quelle_typ`: `ordner`, `http` oder `starter` (siehe unten). Fehlt er: `http`, wenn nur `url` gesetzt ist, `ordner`, wenn
  `quelle` gesetzt ist, sonst `starter` (Normalfall fuer Spieler). **Ohne Konfigurationsdatei laeuft die Mod also mit
  `quelle_typ=starter`, `ordner_je_welt=true` und leerer `adressen`-Liste**; Bestehende Konfigurationen mit `quelle` oder
  `url` bleiben unveraendert gueltig (der Starter und der Mod-Katalog "Client-Mods" legen keine Datei an).
- `quelle` (nur `ordner`): Ordner mit `r.X.Z.mca`, oder ein Weltordner (gesucht wird `region/` bzw.
  `dimensions/minecraft/overworld/region/`). Nur die Overworld wird bedient.
- `url` (nur `http`): Basis-URL des Koordinators (`http://` oder `https://`, ein Pfadpraefix ist erlaubt).
  Umleitungen werden nicht verfolgt (das Token bleibt beim Dienst). Ein Token ueber `http://` zu einem
  nicht lokalen Rechner wird mit einer Warnung gemeldet; fuer echte Server `https` verwenden.
- `token` (nur `http`): Bearer-Token, wird als `Authorization: Bearer ...` gesendet. Es wird nie
  geloggt oder in Meldungen ausgegeben.
- `drosselung_ms`: Mindestabstand zwischen zwei Einspeisungen (1 bis 1000, Standard 12).
- `max_chunks`: Hoechstzahl Chunks je Lauf (Standard 2000). Stoesst ein Lauf daran, folgt nach
  mindestens 15 s ein Folgelauf, bis alles geholt ist.
- `intervall_s`: Abstand zwischen zwei Abgleichen (10 bis 86400, Standard 300); `0` = nur beim Beitritt
  und beim Bereichswechsel.

### Quelle `starter` (Normalfall fuer Spieler)

Der Koordinator kennt kein Token fuer die Mod: er prueft die Anmeldung des Spielers ueber tunneld. Deshalb gibt es fuer
Spieler **keine** `url`/`token` in der Konfiguration; die Mod spricht mit dem lokalen Weiterleiter des Wanderwelt-Starters
(`127.0.0.1`, Paket `internal/starter/lodproxy`), der nur die LOD-Abfragen mit der Anmeldung des Starters weiterreicht.

```json
{ "quelle_typ": "starter" }
```

- Der Starter schreibt beim Start `%LOCALAPPDATA%\wanderwelt\lodsync-starter.json` (nur fuer das eigene Konto lesbar):
  `{"version":1,"laeuft":true,"port":N,"token":"<Geheimnis>","pid":N,"gruppen":[{"adresse":"mc.example:15565","name":"..."}]}`.
  Das Geheimnis ist je Start des Starters neu. Beim Beenden loescht der Starter die Datei (oder setzt `"laeuft":false`).
- Die Mod liest die Datei **vor jedem Abgleich**, prueft sie (Version 1, `laeuft` nicht `false`, Port, Geheimnis, Prozess
  `pid` lebt noch, Port erreichbar) und sendet bei jeder Anfrage `X-Wanderwelt-Token: <Geheimnis>` und
  `X-Wanderwelt-Server: <Adresse des verbundenen Servers>` (`getCurrentServer().ip`, wie im Servereintrag). Daran erkennt der
  Starter die Gruppe (Adresse und Port) und setzt `?welt=<aktive Welt>` selbst. `url`/`token` der Konfiguration gelten nicht
  und werden nie ausgegeben.
- Ort der Datei: `starter_datei` in der Konfiguration, sonst `WANDERWELT_HOME\lodsync-starter.json`, sonst
  `%LOCALAPPDATA%\wanderwelt\lodsync-starter.json`, sonst `<user.home>\AppData\Local\wanderwelt\...`.
- Fehlt die Datei, ist `laeuft` `false`, der Prozess tot, der Port nicht erreichbar, der Server in keiner Gruppe des Starters
  (steht die Gruppenliste in der Datei) oder gibt es keine Serververbindung, tut die Mod **nichts**: der Abgleich endet sofort
  mit einer Meldung, dieselbe Ursache steht nur **einmal** im Log (Warnung `Quelle starter: ...`). Kein Absturz, keine Schleife;
  der naechste Abgleich (Autostart, Intervall, Bereichswechsel) prueft neu und arbeitet, sobald der Starter da ist.
- Download, Retry, Entkopplung und Pruefungen sind die der HTTP-Quelle (`HttpQuelle` ist nur um zusaetzliche Kopfzeilen und
  den Text bei 401/403 erweitert). Der Weiterleiter antwortet bei einem falschen Geheimnis 401, bei unbekannter Serveradresse 404,
  wenn die Gruppe nicht erreichbar ist 503, bei zu vielen gleichzeitigen Anfragen (4) 429 mit `Retry-After`.

## Ablauf

Beim Beitritt zu einem Server wartet die Mod etwa 10 s (Autostart) und gleicht dann ab. Weitere
Abgleiche: nach `intervall_s`, nach einer halben Region (16 Chunks) Bewegung, und als Folgelauf nach
`max_chunks` (jeweils mindestens 15 s nach dem letzten Start). Ein Abgleich holt nur, was neu oder
geaendert ist, ordnet nach Naehe zum Spieler, wandelt mit Minecrafts eigenem Code um und speist
gedrosselt ein. Neu live gesehene Chunks bleiben durch die Vorrangregel geschuetzt.
`/lodsync scan [voll]` startet einen Lauf (mit `voll` wird der Merkstand der Quelle verworfen),
`/lodsync status` zeigt den Stand, `/lodsync stop` bricht ab.

Vorrangregel (`Vorrang.java`, rein, mit JUnit-Tests): ein Chunk wird nur eingespeist, wenn sein
Zeitstempel (Sekunden) neuer ist als der Stand, den der Client zuletzt live gesehen hat
(`ClientChunkEvents.CHUNK_LOAD`/`CHUNK_UNLOAD`), nicht gerade live geladen ist und dieser Quellstand
nicht schon eingespeist wurde. Chunks mit anderer DataVersion oder Status ungleich `full` werden
verworfen (kein Datenfixer).

### HTTP-Quelle (Stufe 2)

Vertrag: `GET /v1/lod/stand` (JSON `generation, mc_version, data_version, regionen[{x,z,tag,chunks}]`)
und je Region `GET /v1/lod/region/{x}/{z}?since=<unix-sekunden>` (Binaerstrom aus Datensaetzen
`int32 chunkX, int32 chunkZ, int32 zeitstempel, int32 laenge, uint8 kompression, byte[laenge-1] daten`,
Big Endian). Umsetzung in `HttpQuelle.java` (Abgleich) und `RegionStrom.java` (Parser):

- `epoche` (Text, aus `/stand`; fehlt bei älteren Diensten): wechselt sie gegenüber dem letzten Abgleich (neue Welt,
  zurückgeholter Stand, Dienst neu gestartet) oder fällt `generation`, verwirft die Mod ihren Merkstand **und** die
  Vorrang-Staende der schon eingespeisten Chunks (ein zurückgeholter Stand hat ältere Zeitstempel) und holt alles neu.
  Ein bloßes Steigen von `generation` (jeder Zwischenstand des Hosts) ändert nichts.
- `data_version` ungleich der des Clients: es wird **nichts** eingespeist, die Mod meldet das im Log
  (`WARNUNG Datenversion: ...`) und im Chat-Befehl `/lodsync status`; bei jedem Abgleich wird neu geprueft.
- Regionen werden nach Abstand zur Spielerposition geholt (naechste zuerst). Regionen, deren `tag`
  sich seit dem letzten vollstaendigen Abgleich nicht geaendert hat (oder die leer sind), werden
  uebersprungen. Der Merkstand (`tag`, `since` je Region) liegt nur im Speicher und wird bei jedem
  Beitritt verworfen (keine Datei auf der Platte: so kann ein geloeschter DH-Datenordner oder ein
  anderer Server nie zu veralteten LODs fuehren).
- `since` je Region = (hoechster Zeitstempel, den der Dienst fuer diese Region geliefert hat) - 1. Er
  stammt nur aus Zeitstempeln des Dienstes, nie aus der Uhr des Clients. Das "-1" haelt eine Aenderung
  in derselben Sekunde nicht zurueck; schon eingespeiste Staende erkennt die Vorrangregel. Der Merkstand
  einer Region wird nur gesetzt, wenn sie sauber zu Ende gelesen wurde und kein Chunk fehlgeschlagen ist
  (DH lehnt ab, Abbruch, `max_chunks`); sonst wird sie beim naechsten Abgleich mit dem alten `since` erneut geholt.
- **Download und Einspeisung sind entkoppelt.** Eine Region wird zuerst zuegig komplett geholt (Strom lesen, Saetze
  streamend parsen und pruefen, die Nutzdaten als `byte[]` im Speicher halten) und die HTTP-Antwort sofort
  geschlossen; erst danach speist die Mod die Chunks in DHs Tempo (`drosselung_ms`) ein. Der Dienstplatz
  (Grenzen im Dienst: `lod.max_gleichzeitig` / `lod.max_je_konto`) ist so nur die Uebertragungszeit belegt (Sekunden),
  nicht die ganze Einspeisezeit (vorher 10 bis 14 s je Region bei 12 ms Drossel). Waehrend die aktuelle Region
  eingespeist wird, laedt ein einziger Hilfsfaden (`lodsync-laden`) die naechste vor (naechste zur Spielerposition
  zuerst): hoechstens eine Region in der Einspeisung und eine vorgeladene im Speicher, nie mehr als eine offene
  Antwort je Mod-Client (der Dienst erlaubt mehr je Konto; der Rest bleibt fuer andere Instanzen). Das Vorladen
  entfaellt, wenn `max_chunks` ohnehin in der aktuellen Region erreicht wird. Je Region sind hoechstens 64 MiB
  Nutzdaten im Puffer (`HttpEinstellungen.maxPufferBytes`, Regionen liefern normal 5 bis 25 MB): darueber scheitert
  die Region mit einer klaren Meldung (ohne Wiederholung und ohne den Lauf zu beenden), die anderen laufen weiter.
  Chunks werden nach dem Einspeisen freigegeben. Die Vorrangregel wird beim Laden (spart Bytes) **und noch einmal
  unmittelbar vor dem Einspeisen** geprueft; ein Chunk, den der Spieler waehrend der Wartezeit live gesehen hat,
  wird nicht mehr ueberschrieben. Stopp, Welt verlassen (`DISCONNECT`) und Unterbrechung brechen den laufenden
  Download ab und verwerfen die Puffer; der Hilfsfaden endet mit dem Abgleich. Der Merkstand wird wie vorher nur
  gesetzt, wenn die Region vollstaendig gelesen **und** sauber eingespeist wurde. Der Bericht (`/lodsync status`,
  Log) nennt "Dienstplatz je Region hoechstens X s" und "Puffer hoechstens Y MB".
- Pruefungen: Satzlaenge
  `1 ... 2 MiB` vor jeder Allokation, Koordinaten muessen in der angefragten Region liegen, kein
  Chunk doppelt, Kompressionsart 1 bis 4, Obergrenze je Region (256 MiB) und fuer `/stand` (8 MiB, max.
  200000 Regionen). Bei Unsinn wird die Region abgebrochen (keine Wiederholung), die uebrigen Regionen
  laufen weiter.
- Zeitgrenzen: Verbindung 10 s, Antwortkopf 60 s, Leerlauf im Strom 30 s (haengt ein Lesezugriff
  laenger, wird die Verbindung geschlossen). Wiederholung (4 Versuche, Backoff 1 s/2 s/4 s) bei
  Netzfehler, Zeitueberschreitung, abgeschnittenem Strom und 5xx; bei 429 (Dienst voll: Grenzen `lod.max_gleichzeitig` gesamt und
  `lod.max_je_konto` je Konto, Standard 8 und 3, frueher fest 4 und 2; jede Antwort haelt ihren Platz, solange der Client sie liest, also nur die Ladezeit) wartet die Mod `Retry-After` plus etwas
  Streuung und fragt bis zu 30 Mal erneut, getrennt vom Budget der anderen Fehler. `Retry-After` (Sekunden) wird
  beachtet und auf 60 s begrenzt. 401/403 (Token abgelehnt) und andere 4xx werden nicht wiederholt und
  melden einen klaren Text. Drei Regionen in Folge mit Netz-/Dienstfehler beenden den Lauf.

## Bauen und testen

JDK 25 noetig (`java` im PATH ist hier 21):

```
set JAVA_HOME=C:\PythonProject\tools\jdk-25        (PowerShell: $env:JAVA_HOME=...)
gradlew build          # Jar: build/libs/wanderwelt-lodsync-26.2-<version>.jar
gradlew test           # JUnit: Vorrang, Region-Kopf/-Chunks, Kompression, Config, RegionStrom, HttpQuelle, StarterDatei/StarterQuelle (Quelle `starter`)
```

`StarterQuelleTest` prueft die Quelle `starter` gegen einen Weiterleiter-Ersatz im Test-Code (JDK-`HttpServer`, prueft
`X-Wanderwelt-Token`/`X-Wanderwelt-Server` wie der echte Weiterleiter und reicht an den `TestDienst` weiter): Kopfzeilen, Datei fehlt,
`laeuft:false`, toter Prozess, Port zu, Server ohne Gruppe, falsches/neues Geheimnis, Meldung nur einmal. Den echten Go-Weiterleiter
gegen die Mod fuehrt `go run ./cmd/lodproxy-test` aus: Test-Starter
neben `cmd/lodtest-harness` (`-adresse` = Adresse, mit der der Dev-Client verbindet), in der Konfiguration
`{"quelle_typ":"starter","starter_datei":"<Pfad der Datei, die lodproxy-test schreibt>"}`.

`HttpQuelleTest` startet einen JDK-`HttpServer` (`TestDienst`, nur im Test-Code) auf 127.0.0.1 und
prueft Abgleich, `since`, Tag-Ueberspringen, Auth, Datenversion, 429/503-Wiederholung, abgeschnittene
und haengende Antworten, boesartige Antworten.

Gegen den **echten** Dienst (Go-Koordinator, Testwerkzeug `cmd/lodtest-harness`):
`go run ./cmd/lodtest-harness -dir <leerer Ordner> -quelle <Ordner mit r.X.Z.mca> -level <level.dat>` im Repo-Wurzelordner,
dann `url` auf `http://127.0.0.1:8780` und `token` auf `testtoken-1` stellen. Messlaeufe ohne Minecraft:
`gradlew httpMessung -PmessArgs="http://127.0.0.1:8780 testtoken-1 <data_version> 3"` und Lasttest mit mehreren Konten
`gradlew httpLast -PlastArgs="http://127.0.0.1:8780 <data_version> testtoken-1,testtoken-2,testtoken-3 2 1 12"`
(Runden, Clients je Konto, Drossel ms je Chunk).

Testdienst von Hand (bedient den Vertrag aus einem Ordner mit `.mca`-Dateien, liest bei jeder Anfrage neu):

```
gradlew testDienst -PdienstOrdner=C:/pfad/region -PdienstPort=8765 -PdienstToken=geheim
```

Kompilierzeit nur die DH-API (`maven.modrinth:distanthorizonsapi:7.2.0`, `compileOnly`), zur Laufzeit
im Dev-Client das volle DH (`localRuntime`, `maven.modrinth:distanthorizons:3.3.3-26.2`).
`gradlew runClient -PlodsyncOhneDh` startet ohne DH (Mod muss dann nichts tun).

## Versuchsaufbau (Dev-Client gegen dedizierten Server ohne DH)

1. Fabric-Server 26.2 (z. B. `https://meta.fabricmc.net/v2/versions/loader/26.2/0.20.1/1.1.2/server/jar`)
   in einen Ordner ausserhalb des Repos, `online-mode=false`, `view-distance=4`,
   `pause-when-empty-seconds=-1`, `server-ip=127.0.0.1`, kleine neue Welt; mit `/forceload add` einige
   hundert Chunks erzeugen, `save-all flush`, die `region/*.mca` in einen Quellordner kopieren.
2. `run/` ist per .gitignore ausgenommen; im Versuch war es ein Verzeichnis-Link in den Scratchpad.
   Dort `options.txt` (`renderDistance:4`) und `config/wanderwelt-lodsync.json` anlegen
   (fuer HTTP zusaetzlich `quelle` auf den Ordner setzen, wenn `probe wahl` benutzt werden soll).
3. Client starten, tritt per QuickPlay bei, Steuerung ueber eine Textdatei:

```
gradlew runClient -PlodsyncServer=localhost:25599 -PlodsyncManuell
```

   Mit `-PlodsyncManuell` startet die Mod nicht von selbst, sondern fuehrt Zeilen aus
   `run/lodsync-befehl.txt` aus (Datei wird nach dem Lesen geloescht; Ergebnis steht in
   `run/logs/latest.log`, Zeilen mit `[lodsync]`). Mit `-PlodsyncFernsteuerung` laeuft derselbe
   Befehlskanal bei normalem Autostart und wiederholten Abgleichen; `-PlodsyncMessung` wartet nach
   jedem Lauf, bis DH fertig ist (nur Messung, blockiert den naechsten Lauf bis dahin).

| Zeile | Wirkung |
|---|---|
| `probe wahl 6` | waehlt 6 fertige Quell-Chunks ausserhalb der Sichtweite und merkt sie (liest `quelle`) |
| `probe NAME` | schreibt fuer diese Chunks die LOD-Daten (Spalte in der Chunk-Mitte, Oberflaeche, Summen ueber 16x16 Spalten) als `PROBE[NAME]` ins Log |
| `probe NAME X Z` | dasselbe fuer einen Chunk |
| `scan [voll]` / `status` / `stop` | Lauf starten (`voll`: Merkstand verwerfen), Stand, Abbruch |

Beispiel fuer den Aktualisierungstest: `probe wahl 6`, `probe vorher`, `scan`, (warten bis
"DH-Verarbeitung abgeschlossen"), `probe stand1`; auf dem Server eine Saeule bauen
(`fill ...`), `save-all flush`, die Region-Dateien neu in den Quellordner kopieren, `scan`,
`probe stand2`.

Hinweise: Die DH-Daten liegen unter `run/Distant_Horizons_server_data/` und bleiben zwischen Starts
erhalten; fuer eine leere Ausgangslage den Ordner loeschen. DH-Leseaufrufe (`probe`) blockieren und
duerfen nicht auf dem Render-Thread laufen (sie laufen deshalb auf einem eigenen Faden).

## Ordner je Welt (DH-Ablage)

Distant Horizons (DH) legt Mehrspieler-LODs unter `<Spielordner>/Distant_Horizons_server_data/<Servername>/<Dimension>`
ab. Die Mod haengt sich in DHs offiziellen Hook `IDhApiSaveStructure` (`DhApi.overrides`) ein und macht daraus

```
<Spielordner>/Distant_Horizons_server_data/<Servername>@<Kennung>/<Dimension>
```

`<Kennung>` ist die **Wanderwelt-Welt-ID** des Servers (`w-<16 Hex>`, z. B. `Minecraft+Server@w-fe48b75e18550d78`, siehe
"Welt-ID vom Server"), und wenn der Server keine schickt und `ordner_je_welt: true` ausdruecklich in der Datei steht, der gehashte Weltseed (16 Stellen Hex, klein, z. B.
`Minecraft+Server@b0199e4cddf1cad8`). Alle
Dimensionen einer Welt liegen so unter einem Ordner; eine andere Welt unter derselben Adresse bekommt einen anderen
Ordner, und beim Zurueckwechseln ist der alte Stand sofort wieder da. Der Ordner `<Dimension>` bleibt unveraendert (DH
setzt dort selbst schon `<Seed-Kennung>@<Dimension>` ein, siehe Grenzen).

- Der Seed-Hash ist der Wert, den der Server dem Client ohnehin schickt (SHA-256 des Seeds, `BiomeManager.biomeZoomSeed`
  des `ClientLevel`), nicht der Seed selbst. Kein Starter, keine Server-Aenderung noetig. Gelesen wird er ueber einen
  Access Widener (`wanderwelt-lodsync.accesswidener`, Namespace `official`, wird von Loom und Fabric Loader angewandt).
- Wirksam nur fuer Mehrspieler-Client-Level mit Server-Verbindung. Einzelspieler, Replay und Level mit anderer
  Ablagestruktur bekommen `null` (= DH-Standard); ebenso, wenn der Seed nicht lesbar ist. Jeder dieser Gruende steht
  einmal je Spielstart im Log (`[lodsync] Ordner je Welt: ...`). Der Hook legt selbst nichts an, den Ordner erzeugt DH;
  die Mod loescht und verschiebt nichts. Im Log steht der Seed-Hash nur gekuerzt; DHs eigene Zeile
  `Save folder overridden from [...] -> [...]` nennt den ganzen Pfad.
- Anmeldung: beim Modstart (vor dem ersten Level-Load), Prioritaet 20 (Standard 10). Ein schon gebundener Override wird
  vorgeschaltet (er antwortet zuerst, die Mod haengt ihre Kennung an dessen Ergebnis). Ein
  `DhApiAfterDhInitEvent` meldet im Log, ob die Bindung nach DHs Start noch die wirksame ist.

Konfiguration (`config/wanderwelt-lodsync.json`, unabhaengig von der Quelle, wirkt auch ohne `quelle`/`url`):

```json
{ "ordner_je_welt": true, "adressen": ["mc.example.org", "192.168.0.5:25570"] }
```

- `ordner_je_welt` (bool, Standard `true`): `false` schaltet den Hook aus. Ohne Datei (Standard) wirkt der Hook **nur mit einer
  Welt-ID vom Wanderwelt-Server** (Ordner `<Server>@w-<Welt-ID-Hash>`); ohne ID bleibt DHs Standardordner, es gibt keinen
  Seed-Hash-Override (fremde Server bleiben unangetastet). Steht `"ordner_je_welt": true` **ausdruecklich** in der Datei (bestehende
  Konfigurationen), gilt wie bisher auch der Seed-Hash als Rueckfall (`<Server>@<Seed-Hash>`, siehe Tabelle). DH trennt Welten
  mit verschiedenem Seed schon selbst; der Hook trennt zusaetzlich gleiche Seeds mit verschiedener Welt-ID.
- `adressen` (Liste, Standard leer = alle Mehrspieler-Server): Hostnamen oder `host:port` (auch IPv4, IPv6 als
  `[::1]`/`[::1]:25565`). Ist die Liste nicht leer, gilt der Hook nur fuer Verbindungen zu diesen Adressen; verglichen wird
  mit der Adresse des Servereintrags (`getCurrentServer().ip`), ohne Gross-/Kleinschreibung und ohne Punkt am Ende. Ohne
  Port im Eintrag passt jeder Port; mit Port muss er stimmen (fehlt er in der Verbindung, gilt 25565). Ein nicht lesbarer
  Eintrag trifft nie zu (eine Liste mit nur kaputten Eintraegen wird also nicht zu "alle", sie warnt im Log).

### Welt-ID vom Server

Ein Wanderwelt-Server (Server-Mod `chatverlauf` ab 1.3.0) liest die Datei `wanderwelt-weltid.txt` aus dem Weltordner (der
Starter legt sie beim ersten Hosten an; sie wandert als normale Weltdatei mit jedem Stand) und sendet die ID in der
**Konfigurationsphase** (Kanal `wanderwelt:weltid`, ein String) an Clients, die den Kanal kennen. Diese Mod meldet den Kanal
nur an, wenn `ordner_je_welt` an ist (Standard; sonst sendet der Server nichts). Die Konfigurationsphase liegt vor dem Betreten der
Welt, die ID ist also da, bevor DH das erste Level laedt und den Hook fragt (im Log: `Welt-ID empfangen` steht vor
`Ordner je Welt: ... mit Welt-ID`).

- Format: 8 bis 64 Zeichen aus `A-Z a-z 0-9 - _`. Alles andere wird ignoriert (zaehlt als keine ID). Die rohe ID kommt nie in
  einen Pfad: der Ordner heisst `w-` plus die ersten 16 Hex-Stellen von SHA-256(ID) (`WeltIdKennung.java`); der Praefix `w-`
  trennt ihn von den Seed-Ordnern.
- Die ID liegt nur im Speicher (`WeltIdSpeicher`), je Verbindung, und wird beim Start der naechsten Konfiguration und beim
  Trennen verworfen. Server ohne die Mod (auch Vanilla) senden nichts, der Client merkt keinen Unterschied.

Welcher Ordner gilt (Voraussetzung jeweils: Mehrspieler-Level, Adresse passt zu `adressen`):

| `ordner_je_welt` | Server schickt gueltige Welt-ID | Seed lesbar | Ordner (`<Server>/...`) |
|---|---|---|---|
| `false` | egal | egal | DH-Standard `<Server>` (Hook und Kanal aus) |
| Standard (Datei fehlt oder ohne den Schluessel) | ja | egal | `<Server>@w-<16 Hex der ID>` |
| Standard (Datei fehlt oder ohne den Schluessel) | nein (Server ohne Mod, ohne ID-Datei, ungueltige ID) | egal | DH-Standard `<Server>` (kein Seed-Hash-Override) |
| `true` ausdruecklich in der Datei | ja | egal | `<Server>@w-<16 Hex der ID>` |
| `true` ausdruecklich in der Datei | nein | ja | `<Server>@<16 Hex Seed-Hash>` (wie bisher) |
| `true` ausdruecklich in der Datei | nein | nein | DH-Standard |

Grenzen:

- Ohne Welt-ID gilt weiter: gleicher Seed = gleicher Ordner (zwei Welten mit demselben `level-seed` unter derselben Adresse
  teilen sich die LODs). Mit Welt-ID sind sie getrennt, solange die Server verschiedene IDs haben (gemessen).
- Wechselt ein Server von "keine ID" zu "ID" (oder zurueck), liegen die LODs im anderen Ordner (`w-...` statt Seed-Hash) und
  werden dort nicht gefunden; DH baut sie neu auf.
- Wird `ordner_je_welt` umgestellt (oder der Seed-Rueckfall ein- oder ausgeschaltet), liegen schon vorhandene LODs im anderen Ordner und werden dort
  nicht gefunden; DH baut sie neu auf. Alte Ordner raeumt die Mod nicht auf.
- DH 3.3.3 (API 7.2.0) benennt die Dimension schon von sich aus mit dem Seed-Hash (`<base32>@minecraft@@overworld`); Welten
  mit verschiedenem Seed sind dadurch auch ohne diesen Hook getrennt. Der Hook liefert zusaetzlich die Gruppierung je
  Welt (ein Ordner je Welt, ein Name, den ein Launcher kennen kann) und haengt nicht davon ab, dass DH das beibehaelt.

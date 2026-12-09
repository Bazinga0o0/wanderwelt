# Neuigkeiten in wanderwelt

Diese Datei steckt im Starter und erscheint im Fenster auf dem Reiter
„Neuigkeiten“. Sie ist für Spielerinnen und Spieler geschrieben: kurze
Sätze, nichts Internes.

Format: Jede Version beginnt mit `## <Version> – <Datum als JJJJ-MM-TT>`,
die neueste steht oben. Darunter steht je Zeile ein Eintrag der Art
`- Neu: …`, `- Besser: …` oder `- Behoben: …`. Vor dem Taggen eines Releases
kommt hier der Eintrag der neuen Version hinein; ein Test prüft das.

## 0.1.16 – 2026-12-09
- Behoben: Die Einstellung „Threads für C2ME“ im Reiter Hosten wirkt jetzt. Vorher hat C2ME sie nicht bekommen und fast alle Prozessorkerne belegt, auch die, die dein eigenes Minecraft braucht.
- Besser: Der Server räumt seinen Speicher jetzt in kürzeren Pausen auf (Aikar's Flags). Das verringert kurze Ruckler, wenn viele Chunks geladen werden.

## 0.1.15 – 2026-12-03
- Neu: Sitzt du im selben Netz wie der Host, spielst du jetzt über das lokale Netz statt über den Umweg im Internet. Das senkt die Latenz. Du verbindest dich wie immer mit der Domain; wanderwelt leitet dich nach dem Betreten selbst um. Dabei kann kurz ein Ladebildschirm erscheinen. Die Fernsicht läuft danach weiter.
- Neu: Beim ersten Hosten fragt Windows einmal nach Administratorrechten. wanderwelt legt damit die Firewall-Regel „wanderwelt LAN“ an (TCP 25565, nur für das lokale Netz). Lehnst du ab, fragt wanderwelt 30 Tage lang nicht noch einmal; dann erreichen andere PCs im Netz dich nicht direkt und bleiben auf dem Weg über das Internet.
- Behoben: Das Zahnrad der Einstellungen sitzt jetzt genau mittig in seinem Knopf, auch das Loch in der Mitte – bei jeder Windows-Skalierung.

## 0.1.14 – 2026-12-02
- Neu: Im Reiter „Mods“ sitzt unten rechts eine feste Leiste mit dem Knopf „Änderungen übernehmen“. Sie bewegt sich beim Scrollen nicht mit und erscheint nur, solange deine Haken nicht dem entsprechen, was im Mods-Ordner liegt.

## 0.1.13 – 2026-12-02
- Neu: Die Mod-Bibliothek hat jetzt einen eigenen Reiter „Mods“. Ein grüner Punkt am Reiter zeigt, dass empfohlene Mods (etwa Distant Horizons oder die Fernsicht) noch nicht in Gebrauch sind. Wer eine Mod bewusst abwählt, sieht den Punkt dafür nicht mehr.
- Neu: Die Fernsicht steht unter Distant Horizons. Schaltest du Distant Horizons an, geht die Fernsicht mit an; du kannst sie danach einzeln abwählen. Schaltest du Distant Horizons ab, geht sie mit aus.
- Neu: Die Einstellungen sind jetzt ein Zahnrad oben rechts, links neben der Statusanzeige. Log und Neuigkeiten stehen ganz links in der Leiste.
- Besser: Die Fernsicht ist in der Mod-Bibliothek jetzt vorgewählt.

## 0.1.12 – 2026-12-02
- Neu: Fernsicht mit Distant Horizons. Mit der Client-Mod „lodsync“ holen sich Spieler ferne Chunks vom Koordinator statt vom Host-PC. Das schont die Leitung des Hosts, und die Ferne zeigt den neuesten Stand der Welt. Selbst geladene Chunks gehen immer vor.
- Neu: Unter „Einstellungen › Client“ wählst du Launcher und Profil (Standard-Launcher, Modrinth App, Laby Client). wanderwelt erkennt die Profile und zeigt, welche zu Minecraft und Fabric passen.
- Neu: Fehlt im Standard-Launcher Fabric, bietet wanderwelt an, es in der passenden Version zu installieren.
- Neu: Die Mod-Bibliothek legt Sodium, Distant Horizons, Fabric API und, wenn deine Grafikkarte es kann, Nvidium in den Mods-Ordner deines Profils. Alles nur nach Rückfrage. Bereits vorhandene Mods bleiben unangetastet und werden mitgenutzt.
- Neu: Der Reiter „Neuigkeiten“ zeigt, was sich in welcher Version geändert hat.
- Neu: Die Einstellungen sind aufgeräumt. „Einstellungen“ fasst Hosten, Benachrichtigungen und Client zusammen, „Admin“ die Reiter Mitglieder, Zustand und Server. „Mit Windows starten“ steht jetzt bei Client.
- Neu: Der Koordinator kann ein Update vormerken. wanderwelt holt es, sobald du nicht hostest.
- Besser: Jede Welt bekommt eine eigene Kennung, damit Distant Horizons die Daten verschiedener Welten getrennt ablegt.

## 0.1.11 – 2026-12-01
- Neu: Der Knopf „Spielen“ heißt jetzt „Hosten starten“, solange niemand hostet, und sonst „Mitspielen“ (im Fenster und im Menü des Infobereichs).
- Neu: Auf dem Reiter „Hosten“ gibt es die Einstellung „Minecraft-Launcher beim Klick öffnen“. Sie gilt für diesen PC und ist standardmäßig an.
- Neu: Sicht- und Simulationsweite gelten beim Hosten sofort, ohne Neustart des Servers. Ops können sie auch im Spiel ändern (Befehl /wanderwelt weiten); wanderwelt übernimmt die neuen Werte in dein Profil.
- Besser: Beendet der Host die Welt gerade und lädt den Stand hoch, steht das jetzt so im Fenster. Bei einer Übergabe siehst du den neuen Host.
- Behoben: Der Host wurde beim Beenden kurz als „startet die Welt“ angezeigt. Der Status wird nach dem Ende außerdem sofort neu geholt.

## 0.1.10 – 2026-11-28
- Neu: Der Reiter „Karte“ zeigt die Welt von oben, nur die Landschaft, keine Spieler und keine Positionen. Du kannst sie verschieben und zoomen.
- Besser: E-Mail-Adressen sehen nur noch die Besitzer des Servers, und der Fehlerbericht enthält keine E-Mail-Adresse mehr.
- Besser: Ist keine Übergabe möglich, steht im Log und in der Meldung, warum.
- Besser: Der Server und der Tunnel laufen ohne eigenes Konsolenfenster.
- Besser: Beim Zwischenstand (zum Beispiel bei einer Übergabe) wartet wanderwelt, bis die Weltdateien ruhig sind, und versucht es bei Bedarf erneut.

## 0.1.9 – 2026-11-27
- Neu: Startet der Tunnel nicht, sagt dir wanderwelt das (einmal je Hosten) und nennt den Grund, denn ohne Tunnel kann niemand beitreten.
- Behoben: Fehlt in der Gruppendatei beim Tunnel-Server der Port, ergänzt wanderwelt ihn selbst.

## 0.1.8 – 2026-11-27
- Neu: Der Reiter „Server“ für Admins verwaltet die Whitelist (auch Gäste), Ops und Banns, zeigt die Spielregeln der laufenden Welt und kann Befehle senden.
- Neu: Windows-Hinweise, die du auf dem Reiter „Hosten“ je Ereignis ein- und ausschalten kannst, zum Beispiel wer hostet, wann die Welt online ist, Beitritte, Wartung und Übergaben.
- Neu: „Fehlerbericht erstellen“ (Reiter „Log“ und Menü) packt ein Zip in deinen Downloads-Ordner. Geheimnisse und Benutzerpfade sind entfernt, hochgeladen wird nichts.
- Besser: Bei der Wahl des Hosts zählt jetzt auch der Ping.
- Besser: Das Selbst-Update tauscht das Programm sicherer aus und stellt es nach einem Abbruch selbst wieder her.
- Besser: Die Einrichtung bietet beim Entdecken „Konto anlegen“ an.
- Behoben: Dialoge der Einrichtung waren unter Windows teils abgeschnitten und sind jetzt lesbar.

## 0.1.7 – 2026-11-27
- Neu: Nach einer Wartung am Server setzt die Gruppe das Hosten gemeinsam fort. Wer vorher hostete oder mitspielte, meldet sich automatisch wieder an, und der beste PC wird Host.
- Neu: Der Chat-Verlauf bleibt über Neustarts und Hostwechsel erhalten, und wer der Welt beitritt, sieht die letzten Nachrichten. Admins können ihn je Welt ausschalten und in der Größe begrenzen.
- Neu: Die Version steht im Fenster und im Infobereich.
- Besser: Die Wahl des Hosts gewichtet CPU und Arbeitsspeicher stärker und verlangt Mindestwerte, damit ein zu schwacher PC nicht Host wird.

## 0.1.6 – 2026-11-27
- Neu: Eine Gruppe kann mehrere Welten haben. Admins verwalten sie im Reiter „Welt“ unter „Welten verwalten“, auf „Start“ wählst du die Welt.
- Neu: Der Reiter „Statistik“ zeigt Spielzeit, Hostzeit, Sitzungen und den Anteil an der Hostzeit je Mitglied, gesamt oder für die letzten 30 Tage.
- Neu: Der Reiter „Zustand“ für Admins zeigt die Gesundheit des Servers auf einen Blick, zum Beispiel Speicherplatz, Sicherung und Warnungen.

## 0.1.5 – 2026-11-26
- Neu: Der Reiter „Entdecken“ zeigt Gruppen, denen du beitreten kannst, und fragt den Beitritt für dich an.
- Neu: Du kannst in mehreren Gruppen Mitglied sein. Oben im Fenster wechselst du die Gruppe, das Symbol im Infobereich nennt die aktive.
- Besser: Der Knopf „Beitreten“ in der Discord-Anzeige öffnet wanderwelt. Admins können ihn ausschalten.

## 0.1.4 – 2026-11-26
- Neu: Beitreten mit Gruppencode. Hast du keine Gruppendatei, fragt die Einrichtung nach dem Code, den du aus der Gruppe bekommst. Auf „Start“ kopiert „Gruppencode kopieren“ ihn.
- Neu: Die Discord-Anzeige hat die Knöpfe „Beitreten“ (führt zu einer Seite mit Anleitung) und „wanderwelt herunterladen“.

## 0.1.3 – 2026-11-26
- Neu: Wartung am Server. Der Host sagt sie im Chat an und beendet das Hosten sauber, alle sehen „Wartung am Server – Spielen ist gleich wieder möglich“, und danach kommt „Wartung vorbei, ihr könnt wieder spielen.“
- Neu: Die Discord-Anzeige zeigt beim Hosten und Mitspielen „mit N Freunden“, ohne Namen.
- Neu: Einstellungen von Server-Mods, zum Beispiel das Monster-Limit, kommen von der Gruppe und sind bei allen Hosts gleich.

## 0.1.2 – 2026-11-25
- Besser: Das Zip zum Herunterladen enthält jetzt die Anleitung als README.md sowie Lizenz und Hinweise.
- Behoben: Der Download von 0.1.1 war fehlerhaft gebaut. 0.1.2 ersetzt ihn und enthält alles aus 0.1.1.

## 0.1.1 – 2026-11-25
- Besser: Die Übergabe an einen neuen Host ist zuverlässiger. Fehlgeschlagene Schritte werden wiederholt, die Spieler werden gewarnt und erst nach dem Kopieren der Welt zu Zuschauern, und die Frist für den neuen Host ist länger. Scheitert die Übergabe, spielst du weiter.
- Behoben: Nach einem Update öffnet sich das Fenster mit der neuen Version neu, statt die alte weiterzuzeigen.

## 0.1.0 – 2026-11-24
- Neu: Die Gruppe teilt sich eine Minecraft-Java-Welt. Wer „Spielen“ klickt, verbindet sich mit dem aktuellen Host oder wird selbst Host.
- Neu: Die Welt wird regelmäßig gesichert, standardmäßig alle 5 Minuten. Admins können einen früheren Stand zurückholen.
- Neu: „Spiel für mich beenden“ gibt die Welt an einen Mitspieler-PC weiter, ohne dass jemand rausfliegt.
- Neu: Das Fenster mit den Reitern „Start“, „Welt“, „Hosten“, „Mitglieder“ und „Log“.
- Neu: Einrichtung mit Gruppendatei oder per Beitrittsanfrage, die ein Admin annimmt. Admin und Op sind Rollen, die Admins im Fenster vergeben.
- Neu: wanderwelt aktualisiert sich selbst, erkennt deinen Minecraft-Namen, kopiert eine Notfallkopie der Welt in deine Dokumente und kann im Dauerbetrieb laufen.

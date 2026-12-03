// Package api enthält die JSON-Typen zwischen Starter und Koordinator.
//
// Manifest, Artifact und Profile liegen zusätzlich als YAML-Dateien vor
// (Versions-Manifest auf dem Koordinator, Leistungsprofil beim Starter) und
// tragen deshalb auch YAML-Namen.
package api

import "time"

// Werte von PlayResponse.Role.
const (
	RoleHost   = "host"
	RoleJoin   = "join"
	RoleDenied = "denied"
)

// Score sind die Messwerte, die ein Starter für die Wahl des Hosts meldet.
type Score struct {
	UploadMbps float64 `json:"upload_mbps"`
	CPUScore   float64 `json:"cpu_score"`
	RAMFreeMB  int     `json:"ram_free_mb"`
	RAMTotalMB int     `json:"ram_total_mb"`
	XmxMB      int     `json:"xmx_mb"`
	// PingMs: Median von 7 Round-Trips zum Koordinator in ms (Latenz Host-PC
	// ↔ Koordinator-Server, durch den alle Spieler zum Host laufen); 0 =
	// fehlt (Messung gescheitert oder älterer Starter): in der Host-Wahl
	// neutral. Ein Starter schickt das Feld nur, wenn der Koordinator es
	// kennt (er antwortet auf GET /v1/ping): Ein älterer Koordinator lehnt
	// unbekannte Felder ab.
	PingMs float64 `json:"ping_ms,omitempty"`
}

// PlayRequest: Ein Starter will spielen (oder mit UploadOnly einen sauber
// gestoppten Stand nachreichen, der auf BaseWorldID/BaseGeneration aufbaut).
type PlayRequest struct {
	MachineID      string `json:"machine_id"`
	Score          Score  `json:"score"`
	UploadOnly     bool   `json:"upload_only"`
	BaseWorldID    string `json:"base_world_id"`
	BaseGeneration int64  `json:"base_generation"`
	// GroupWorld: die gewünschte Welt der Gruppe (GroupWorld.ID); fehlt sie
	// (älterer Starter), ist es die erste Welt. Ein Starter schickt sie nur,
	// wenn der Koordinator eine Weltliste kennt (Status.Worlds): Ein
	// älterer Koordinator lehnt unbekannte Felder ab.
	GroupWorld string `json:"group_world,omitempty"`
	// Resume: automatische Bewerbung nach einer Wartung (Fortsetzen); der
	// Starter schickt sie nur, wenn der Status des Koordinators ein Resume
	// trug (ein älterer Koordinator lehnt unbekannte Felder ab). Ohne
	// offenes Fenster antwortet der Koordinator mit "denied" und
	// ReasonResumeClosed.
	Resume bool `json:"resume,omitempty"`
}

// ReasonResumeClosed ist der Grund von "denied", wenn eine Bewerbung mit
// PlayRequest.Resume kein offenes Fortsetzen-Fenster findet; der Starter
// zeigt dazu nichts an.
const ReasonResumeClosed = "Das automatische Fortsetzen nach der Wartung ist nicht (mehr) möglich"

// PlayResponse ist die Antwort auf PlayRequest.
type PlayResponse struct {
	Role             string    `json:"role"` // "host" | "join" | "denied"
	LeaseID          int64     `json:"lease_id"`
	HeadGeneration   int64     `json:"head_generation"`
	WorldID          string    `json:"world_id"`
	Host             *HostInfo `json:"host,omitempty"`
	MinecraftAddress string    `json:"minecraft_address"`
	Reason           string    `json:"reason,omitempty"`
	// GroupWorld und GroupWorldName: die Welt der Gruppe, auf die sich die
	// Antwort bezieht (bei "denied" wegen einer anderen laufenden Welt die
	// laufende); HeadGeneration und WorldID sind der Head dieser Welt.
	// Empty: Die Welt ist noch leer (nur Admins werden Host; der Host lässt
	// Minecraft sie frisch anlegen).
	GroupWorld     string `json:"group_world,omitempty"`
	GroupWorldName string `json:"group_world_name,omitempty"`
	Empty          bool   `json:"empty,omitempty"`
}

// Werte von GroupWorld.Gamemode und .Difficulty ("" = nicht festgelegt: es
// gilt world_settings des Koordinators).
var (
	Gamemodes    = []string{"survival", "creative", "adventure"}
	Difficulties = []string{"peaceful", "easy", "normal", "hard"}
)

// Chat-Verlauf je Welt (Server-Mod mods/chatverlauf): Größengrenze in MiB.
// ChatMiB 0 heißt Standard (ChatMiBStandard).
const (
	ChatMiBStandard = 5
	ChatMiBMin      = 1
	ChatMiBMax      = 50
)

// ChatMiBOrDefault liefert die wirksame Größengrenze: 0 ergibt den Standard.
func ChatMiBOrDefault(mib int) int {
	if mib == 0 {
		return ChatMiBStandard
	}
	return mib
}

// ChatSettings ist die Chat-Einstellung, die der Host in die Konfig-Datei
// der Mod schreibt (HostSettings.Chat). Off: Verlauf aus (die Mod schreibt
// und spielt nichts wieder; vorhandene Dateien bleiben liegen); MiB: wirksame
// Größengrenze (nie 0).
type ChatSettings struct {
	Off bool `json:"off"`
	MiB int  `json:"mib"`
}

// GroupWorld ist eine Welt der Gruppe (Eintrag der Weltliste). ID ist stabil
// (w1, w2, …). HeadGeneration/HeadCreated: der neueste Stand der Welt
// (0 und Nullzeit, solange sie leer ist, Empty). Running: Die Welt läuft
// gerade (Host oder Sammelfenster).
type GroupWorld struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Gamemode   string `json:"gamemode,omitempty"`
	Difficulty string `json:"difficulty,omitempty"`
	// ChatOff: Chat-Verlauf dieser Welt ist aus; ChatMiB: Größengrenze in
	// MiB (0 = Standard, ChatMiBStandard). Fehlen beide (älterer
	// Koordinator), gilt „an, 5 MiB“.
	ChatOff        bool      `json:"chat_off,omitempty"`
	ChatMiB        int       `json:"chat_mib,omitempty"`
	HeadGeneration int64     `json:"head_generation"`
	HeadCreated    time.Time `json:"head_created,omitzero"`
	Empty          bool      `json:"empty,omitempty"`
	Running        bool      `json:"running,omitempty"`
	// Karte: Stand der Karte dieser Welt (nur Oberwelt, Karten-Reiter des
	// Starters); nil, solange es keine gibt (oder bei einem älteren
	// Koordinator). Ältere Starter ignorieren das Feld.
	Karte *KarteInfo `json:"karte,omitempty"`
}

// KarteInfo beschreibt den ausgelieferten Kartenstand einer Welt
// (GET /v1/karte/{welt}/manifest.json hat die Einzelheiten): Version ist das
// format des Manifests, Source die Kennung des gerenderten Stands
// („<Weltkennung>/<Generation>“), Generated die Zeit des Laufs, Tiles die
// Zahl der Kacheln, Levels die Stufen. Bounds: Kachelgrenzen der Stufe 0
// (Kachel x/y wie im Manifest).
type KarteInfo struct {
	Version   int          `json:"version"`
	Source    string       `json:"source"`
	Generated time.Time    `json:"generated"`
	Tiles     int          `json:"tiles"`
	Levels    []int        `json:"levels"`
	Bounds    *KarteBounds `json:"bounds,omitempty"`
}

// KarteBounds sind die Grenzen der vorhandenen Kacheln einer Stufe (beide
// Enden eingeschlossen), wie im Manifest.
type KarteBounds struct {
	XMin int `json:"x_min"`
	XMax int `json:"x_max"`
	YMin int `json:"y_min"`
	YMax int `json:"y_max"`
}

// WorldList ist die Antwort auf GET /v1/worlds: die Welten in der
// Reihenfolge der Liste (die erste ist die Standardwelt) und die Kennung
// der laufenden Welt ("" wenn keine läuft).
type WorldList struct {
	Worlds  []GroupWorld `json:"worlds"`
	Running string       `json:"running,omitempty"`
}

// WorldCreate legt eine Welt an (POST /v1/worlds, nur Admins).
type WorldCreate struct {
	Name       string `json:"name"`
	Gamemode   string `json:"gamemode,omitempty"`
	Difficulty string `json:"difficulty,omitempty"`
	ChatOff    bool   `json:"chat_off,omitempty"`
	ChatMiB    int    `json:"chat_mib,omitempty"` // 0 = Standard
}

// WorldPatch ändert eine Welt (PATCH /v1/worlds/{id}, nur Admins); fehlende
// Felder bleiben unverändert, ein leerer Spielmodus oder eine leere
// Schwierigkeit heißt „nicht festgelegt“.
type WorldPatch struct {
	Name       *string `json:"name,omitempty"`
	Gamemode   *string `json:"gamemode,omitempty"`
	Difficulty *string `json:"difficulty,omitempty"`
	// ChatOff und ChatMiB (0 = Standard, sonst ChatMiBMin–ChatMiBMax) ändern
	// den Chat-Verlauf der Welt.
	ChatOff *bool `json:"chat_off,omitempty"`
	ChatMiB *int  `json:"chat_mib,omitempty"`
}

// HostInfo beschreibt den aktuellen Host.
//
// Datenschutz: Email steht nur in der Antwort an die Person, der sie gehört
// (also nur, wenn der Anfragende selbst der Host ist), sonst fehlt sie. ID ist
// die pseudonyme Kennung des Mitglieds (siehe internal/koord/kennung): stabil,
// nicht umkehrbar, für alle sichtbar; ältere Koordinatoren kennen sie nicht.
// „Bin ich es?“ beantwortet HostInfo.IstIch.
type HostInfo struct {
	Email         string `json:"email,omitempty"`
	ID            string `json:"id,omitempty"`
	MinecraftName string `json:"minecraft_name"`
	MachineID     string `json:"machine_id"`
}

// HeartbeatRequest ist das Lebenszeichen des Hosts samt Spielerliste.
// Ready: Der Server läuft und ist (über tunnel) erreichbar; erst dann
// meldet der Koordinator den Host als bereit (Status.HostReady).
type HeartbeatRequest struct {
	LeaseID   int64    `json:"lease_id"`
	MachineID string   `json:"machine_id"`
	Players   []string `json:"players"`
	Ready     bool     `json:"ready"`
	// StarterVersion: Version des Starters (für die Gesundheit der Admins);
	// ältere Starter senden sie nicht.
	StarterVersion string `json:"starter_version,omitempty"`
	// Ending: Die Sitzung endet (Server stoppt, Schluss-Stand, Übergabe);
	// Ready ist dann false. Der Starter sendet es nur, wenn der Koordinator
	// es kennt (HeartbeatResponse.EndingOK): Ein älterer lehnt unbekannte
	// Felder ab.
	Ending bool `json:"ending,omitempty"`
	// LanAddress: Adresse des Servers im lokalen Netz des Hosts („IP:Port“).
	// Der Starter sendet sie nur, wenn der Koordinator sie kennt
	// (HeartbeatResponse.LanOK); leer: keine (oder nicht mehr).
	LanAddress string `json:"lan_address,omitempty"`
}

// ReleaseRequest gibt den Zuschlag zurück.
type ReleaseRequest struct {
	LeaseID   int64  `json:"lease_id"`
	MachineID string `json:"machine_id"`
}

// Status zeigt, wer hostet und wer drin ist.
//
// HostReady: Der Host hat zuletzt gemeldet, dass sein Server läuft und
// erreichbar ist, und dieses Lebenszeichen ist jünger als 25 s (zwei
// verpasste Lebenszeichen); vorher lädt er noch die Welt oder startet den
// Server, danach ist er vielleicht abgestürzt.
// HostUploading: Der Zuschlag dient nur dem Hochladen eines Stands
// (Nachreichen, Welt übernehmen); einen Server gibt es dann nicht.
// HostEnding: Der Host beendet sein Hosten gerade (Server stoppt, der
// Schluss-Stand wird hochgeladen); er hält den Zuschlag noch, ist aber nicht
// bereit und startet nichts. Ältere Koordinatoren kennen das Feld nicht.
type Status struct {
	Host             *HostInfo `json:"host,omitempty"`
	HostReady        bool      `json:"host_ready"`
	HostUploading    bool      `json:"host_uploading,omitempty"`
	HostEnding       bool      `json:"host_ending,omitempty"`
	Players          []string  `json:"players"`
	HeadGeneration   int64     `json:"head_generation"`
	WorldID          string    `json:"world_id"`
	MinecraftAddress string    `json:"minecraft_address"`
	// LanAddress: Adresse des Servers im lokalen Netz des Hosts. Sie steht
	// nur drin, wenn der Anfragende von derselben öffentlichen Adresse
	// kommt wie der Host (selbes Netz).
	LanAddress string `json:"lan_address,omitempty"`
	// HeadCreated: Zeit des Heads; SnapshotIntervalS: Abstand der
	// Zwischenstände (für „nächster Stand“ im Fenster); RestorePending: ein
	// ausstehendes Zurückholen.
	HeadCreated       time.Time      `json:"head_created,omitempty"`
	SnapshotIntervalS int            `json:"snapshot_interval_s,omitempty"`
	RestorePending    *RestoreNotice `json:"restore_pending,omitempty"`
	// Handover: laufende Übergabe des Hosts an einen neuen Starter.
	Handover *HandoverState `json:"handover,omitempty"`
	// Maintenance: Wartung am Server (angekündigt oder laufend); nil ohne.
	Maintenance *Maintenance `json:"maintenance,omitempty"`
	// Resume: Fortsetzen-Fenster nach einer Wartung (siehe Resume); nil
	// ohne. Ältere Koordinatoren kennen es nicht.
	Resume *Resume `json:"resume,omitempty"`
	// Members: Zahl der Gruppenmitglieder (ohne offene Beitrittsanfragen, ohne
	// Namen); 0: ältere Koordinatoren kennen das Feld nicht.
	Members int `json:"members,omitempty"`
	// NoDiscordJoin: der Admin hat den Beitritt über Discord ausgeschaltet
	// (Knopf „Beitreten“ entfällt); fehlendes Feld = erlaubt.
	NoDiscordJoin bool `json:"no_discord_join,omitempty"`
	// Worlds: die Welten der Gruppe (Weltliste); RunningWorld: die Welt, die
	// gerade läuft (Host oder Sammelfenster, "" wenn keine). WorldID und
	// HeadGeneration oben beschreiben die laufende Welt, sonst die erste.
	// Ältere Koordinatoren kennen beides nicht: Der Starter verhält sich
	// dann wie vor den Welten.
	Worlds       []GroupWorld `json:"worlds,omitempty"`
	RunningWorld string       `json:"running_world,omitempty"`
	// DiscordChannel: Der Koordinator schickt Meldungen der Gruppe an einen
	// Discord-Kanal (nur „an“; die Webhook-Adresse erfährt nie jemand).
	// Fehlendes Feld = aus (auch bei älteren Koordinatoren).
	DiscordChannel bool `json:"discord_channel,omitempty"`
	// Starter: Hinweis auf die Starter-Version im Versions-Manifest des
	// Koordinators (Selbst-Update, siehe StarterHinweis); nil: das Manifest
	// nennt keinen Starter. Ältere Koordinatoren kennen das Feld nicht, ältere
	// Starter ignorieren es.
	Starter *StarterHinweis `json:"starter,omitempty"`
}

// StarterHinweis ist der Hinweis im Status auf die aktuelle Starter-Version
// des Manifests (StarterRelease.Version und .SHA256, nichts sonst): Der
// Starter muss nicht bis zur nächsten Prüfung (alle 6 Stunden) warten, bis er
// von der neuen Version erfährt; er stößt das Selbst-Update gleich an. Geladen
// wird weiterhin über das Manifest (URL, Größe, Hash wie dort), der Hinweis
// ist nur der Anstoß. Ab: nicht vor dieser Zeit (Uhr des Koordinators/PCs);
// Null: sofort.
type StarterHinweis struct {
	Version string    `json:"version"`
	SHA256  string    `json:"sha256"`
	Ab      time.Time `json:"ab,omitzero"`
}

// StarterSHA256 wie StarterRelease.StarterSHA256: SHA-256 als kleingeschriebenes
// Hex ("sha256:" davor erlaubt); ok false, wenn er keiner ist.
func (h StarterHinweis) StarterSHA256() (string, bool) {
	return StarterRelease{SHA256: h.SHA256}.StarterSHA256()
}

// Werte von GroupInfo.You.
const (
	YouMember    = "mitglied"
	YouRequested = "angefragt"
	YouNone      = "keiner"
)

// GroupInfo ist die Antwort auf GET /v1/info (jedes gültige tunnel-Konto,
// auch Nicht-Mitglieder): öffentliche Beschreibung, Mitgliederzahl und der
// eigene Zustand (You: YouMember, YouRequested oder YouNone). Keine Namen,
// keine Adressen.
type GroupInfo struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Members     int    `json:"members"`
	You         string `json:"you"`
}

// Maintenance beschreibt eine Wartung am Server, die der Admin mit
// „wanderwelt-koordinator wartung start“ ausgelöst hat. Since: seit wann
// Spielen abgelehnt wird, StopAt: wann der Host stoppen muss. RemainingS:
// Sekunden bis StopAt nach der Uhr des Koordinators (die Uhr eines PCs kann
// abweichen; ältere Koordinatoren kennen das Feld nicht: 0 bei vergangenem
// StopAt, sonst aus StopAt abzuleiten).
type Maintenance struct {
	Reason     string    `json:"reason"`
	StopAt     time.Time `json:"stop_at"`
	Since      time.Time `json:"since"`
	RemainingS int64     `json:"remaining_s"`
}

// Resume ist das Fortsetzen-Fenster, das der Koordinator beim Ende einer
// Wartung öffnet: Starter, die bei Wartungsbeginn hosteten oder mitspielten,
// bewerben sich alle zum selben Zeitpunkt (OpensInS) um das Hosten; die
// gewöhnliche Wahl des Besten (Sammelfenster) entscheidet. Since ist die
// Kennung der Wartung (Maintenance.Since). Die Zeiten sind Restsekunden nach
// der Uhr des Koordinators (die Uhren der PCs können abweichen); OpensInS ist
// 0, sobald das Fenster begonnen hat, UntilInS die Zeit bis zum Verfall.
type Resume struct {
	Since    time.Time `json:"since"`
	OpensInS int64     `json:"opens_in_s"`
	UntilInS int64     `json:"until_in_s"`
}

// Stufen von HealthWarning.Level.
const (
	WarnInfo    = "info"
	WarnWarnung = "warnung"
	WarnFehler  = "fehler"
)

// Werte von Health.Status (Ampel): höchste Stufe der Warnungen, info zählt
// als ok.
const (
	HealthOK      = "ok"
	HealthWarnung = "warnung"
	HealthFehler  = "fehler"
)

// HealthWarning ist eine Warnung der Gesundheit (deutscher Text).
type HealthWarning struct {
	Level string `json:"level"` // WarnInfo | WarnWarnung | WarnFehler
	Text  string `json:"text"`
}

// HealthDisk: Speicherplatz des Dateisystems von data_dir.
type HealthDisk struct {
	FreeBytes  int64 `json:"free_bytes"`
	TotalBytes int64 `json:"total_bytes"` // 0: unbekannt
}

// HealthHost: der aktuelle Host (Zuschlag).
type HealthHost struct {
	MinecraftName string    `json:"minecraft_name,omitempty"`
	MachineID     string    `json:"machine_id"`
	UploadOnly    bool      `json:"upload_only,omitempty"`
	LastBeat      time.Time `json:"last_beat"` // letztes Lebenszeichen
}

// HealthStarter: Starter-Version eines zuletzt gesehenen PCs.
type HealthStarter struct {
	MinecraftName string    `json:"minecraft_name,omitempty"`
	MachineID     string    `json:"machine_id"`
	Version       string    `json:"version"`
	Seen          time.Time `json:"seen"`
}

// HealthBackup: letzte Sicherung (data_dir/sicherung.json); fehlt die Datei,
// ist Known false.
type HealthBackup struct {
	Known  bool      `json:"known"`
	Time   time.Time `json:"time,omitzero"`
	Target string    `json:"target,omitempty"`
}

// HealthPrune: Ergebnis des letzten Aufräumlaufs seit dem Start des
// Koordinators; ohne Lauf nil. Probe: Lauf während einer Wartung (nur
// gerechnet, nichts gelöscht; dann die Zahlen, was gelöscht würde). Error:
// der Lauf ist fehlgeschlagen.
type HealthPrune struct {
	Time        time.Time `json:"time"`
	Probe       bool      `json:"probe,omitempty"`
	Error       string    `json:"error,omitempty"`
	Generations int       `json:"generations,omitempty"`
	Blobs       int       `json:"blobs,omitempty"`
	Bytes       int64     `json:"bytes,omitempty"`
}

// HealthKarte: Zustand der Kartenerzeugung. Enabled: die Erzeugung ist an
// (karte.binary gesetzt und vorhanden); LastRun und LastDurationMs: der letzte
// erfolgreiche Lauf; SizeBytes und Tiles: Größe und Zahl der Kacheln aller
// Welten; Error: der letzte Fehler (ohne Geheimnisse), ErrorTime: wann.
type HealthKarte struct {
	Enabled        bool      `json:"enabled"`
	Running        bool      `json:"running,omitempty"`
	LastRun        time.Time `json:"last_run,omitzero"`
	LastDurationMs int64     `json:"last_duration_ms,omitempty"`
	SizeBytes      int64     `json:"size_bytes"`
	Tiles          int       `json:"tiles"`
	Error          string    `json:"error,omitempty"`
	ErrorTime      time.Time `json:"error_time,omitzero"`
}

// Health ist die Antwort auf GET /v1/health (nur Admins): was ein Admin
// sonst im Log des Servers nachsieht.
type Health struct {
	Version string    `json:"version"`
	Started time.Time `json:"started"`
	UptimeS int64     `json:"uptime_s"`
	// Disk: nil, wenn der Koordinator den Speicherplatz nicht ermitteln kann.
	Disk *HealthDisk `json:"disk,omitempty"`
	// StoreBytes: Größe des Speichers (Blobs aller behaltenen Stände);
	// StoreKnown false, solange sie nicht ermittelt ist.
	StoreBytes int64 `json:"store_bytes"`
	StoreKnown bool  `json:"store_known"`
	// Weltstand: Head (ohne Welt WorldID leer) und Zeit des letzten Uploads
	// (= des Heads).
	WorldID        string    `json:"world_id"`
	HeadGeneration int64     `json:"head_generation"`
	HeadCreated    time.Time `json:"head_created,omitzero"`
	// WorldName: Name der Welt der Gruppe, auf die sich der Weltstand
	// bezieht (die laufende, sonst die erste); Running: sie läuft gerade.
	// Worlds: Zahl der Welten der Gruppe.
	WorldName    string          `json:"world_name,omitempty"`
	WorldRunning bool            `json:"world_running,omitempty"`
	Worlds       int             `json:"worlds,omitempty"`
	Host         *HealthHost     `json:"host,omitempty"`
	Starters     []HealthStarter `json:"starters,omitempty"`
	OpenJoins    int             `json:"open_joins"`
	Maintenance  *Maintenance    `json:"maintenance,omitempty"`
	Backup       HealthBackup    `json:"backup"`
	Prune        *HealthPrune    `json:"prune,omitempty"`
	// Karte: der Karten-Dienst (nil, solange nichts eingerichtet oder erzeugt ist).
	Karte *HealthKarte `json:"karte,omitempty"`
	// ManifestStarter: Starter-Version im Manifest ("" ohne).
	ManifestStarter string          `json:"manifest_starter,omitempty"`
	Status          string          `json:"status"` // HealthOK | HealthWarnung | HealthFehler
	Warnings        []HealthWarning `json:"warnings"`
}

// Me beschreibt das anfragende Mitglied (die eigene E-Mail-Adresse und die
// eigene Kennung; ID fehlt bei älteren Koordinatoren).
type Me struct {
	Email            string `json:"email"`
	ID               string `json:"id,omitempty"`
	MinecraftName    string `json:"minecraft_name"`
	Admin            bool   `json:"admin"`
	Op               bool   `json:"op"`
	MinecraftAddress string `json:"minecraft_address"`
	// PendingJoins: Zahl der offenen Beitrittsanfragen (nur für Admins,
	// sonst nicht gesetzt).
	PendingJoins int `json:"pending_joins,omitempty"`
}

// Stats ist die Antwort auf GET /v1/stats (jedes Mitglied): Spielzeit,
// Hostzeit und Host-Sitzungen je Mitglied, gesamt und in den letzten 30
// Tagen (heute und die 29 Tage davor, Tage nach UTC). Gezählt wird im
// Takt der Lebenszeichen des Hosts (Genauigkeit etwa 10 s je Beitritt,
// Austritt und Hostbeginn); Mitglieder heißen wie in der Mitgliederliste
// (Minecraft-Name, nie E-Mail). Since: seit wann gezählt wird (Null: noch
// nichts); Daten davor gibt es nicht.
type Stats struct {
	Since  time.Time   `json:"since,omitzero"`
	Total  StatsPeriod `json:"total"`
	Last30 StatsPeriod `json:"last_30_days"`
	// RunningWorld: Name der Welt, die gerade läuft ("" wenn keine). Die
	// Zahlen zählen die ganze Gruppe, nicht je Welt.
	RunningWorld string `json:"running_world,omitempty"`
}

// StatsPeriod sind die Zahlen eines Zeitraums. HostTotalS: Summe der
// Hostzeit aller aufgeführten Mitglieder (Grundlage von MemberStats.HostShare).
type StatsPeriod struct {
	HostTotalS int64         `json:"host_total_s"`
	Members    []MemberStats `json:"members"`
}

// MemberStats sind die Zahlen eines Mitglieds. PlayS: Zeit auf dem Server,
// HostS: Zeit mit dem Zuschlag als Host (auch beim Laden der Welt),
// HostSessions: Zahl der Host-Sitzungen, HostShare: Anteil an der gesamten
// Hostzeit (0 bis 1; 0 ohne Hostzeit).
type MemberStats struct {
	MinecraftName string  `json:"minecraft_name"`
	PlayS         int64   `json:"play_s"`
	HostS         int64   `json:"host_s"`
	HostSessions  int     `json:"host_sessions"`
	HostShare     float64 `json:"host_share"`
}

// FileEntry ist eine Datei eines Weltstands. Path ist relativ zum
// Weltordner und `/`-getrennt.
//
// Ohne Rezept ist die Datei der Blob SHA256. Mit Rezept (zerlegte
// Regionsdateien) ist Recipe der Hash eines Rezept-Blobs (siehe
// EncodeRecipe), und die Datei ist die Aneinanderreihung der dort gelisteten
// Segment-Blobs; SHA256 und Size beschreiben dann die ganze Datei, einen
// Blob dafür gibt es nicht, und die Segmentgrößen ergeben zusammen Size.
type FileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Recipe string `json:"recipe,omitempty"`
}

// Segment ist ein Stück einer zerlegten Datei, als eigener Blob abgelegt
// und in ihrem Rezept gelistet.
type Segment struct {
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Generation ist ein angenommener Stand der Welt.
type Generation struct {
	Number  int64     `json:"number"`
	Parent  int64     `json:"parent"`
	WorldID string    `json:"world_id"`
	Created time.Time `json:"created"`
	// HostEmail: die E-Mail-Adresse des Hosts, nur in der Antwort an ihn
	// selbst (sonst leer); HostID: seine pseudonyme Kennung (nur in Antworten
	// des Koordinators, nie in der gespeicherten Datei).
	HostEmail        string      `json:"host_email,omitempty"`
	HostID           string      `json:"host_id,omitempty"`
	MachineID        string      `json:"machine_id"`
	LeaseID          int64       `json:"lease_id"`
	MinecraftVersion string      `json:"minecraft_version"`
	Files            []FileEntry `json:"files"`
	// Players: wer beim Einreichen online war (Minecraft-Namen);
	// RestoredFrom: der Stand, dessen Inhalt ein Zurückholen übernommen hat.
	Players      []string `json:"players,omitempty"`
	RestoredFrom *GenRef  `json:"restored_from,omitempty"`
}

// CommitRequest reicht einen Stand ein. Er baut auf Generation
// BaseGeneration der Welt BaseWorldID auf (beides leer bzw. 0, solange es
// noch keine Welt gibt); Generationsnummern beginnen in jeder Welt bei 1,
// darum zählt die Welt mit. NewWorld macht ihn zur neuen Gruppenwelt (Welt
// übernehmen); die Basis zählt dann nicht.
type CommitRequest struct {
	LeaseID          int64       `json:"lease_id"`
	MachineID        string      `json:"machine_id"`
	BaseWorldID      string      `json:"base_world_id"`
	BaseGeneration   int64       `json:"base_generation"`
	NewWorld         bool        `json:"new_world"`
	MinecraftVersion string      `json:"minecraft_version"`
	Files            []FileEntry `json:"files"`
	// Players: wer beim Einreichen online war (Minecraft-Namen).
	Players []string `json:"players,omitempty"`
}

// HostSettings bekommt der Host-Starter vor dem Serverstart:
// Welt-Einstellungen (server.properties), Whitelist und Ops.
//
// SnapshotIntervalS: Abstand der Zwischenstände in Sekunden
// (snapshot_interval des Koordinators). Fehlt er (älterer Koordinator) oder
// liegt er außerhalb von MinSnapshotIntervalS–MaxSnapshotIntervalS, nimmt
// der Host 5 Minuten.
//
// EmptyTimeoutS: Leerlauf-Frist in Sekunden (empty_timeout des
// Koordinators): So lange ohne Spieler, dann endet die Host-Sitzung (außer
// im Dauerbetrieb). Fehlt sie (älterer Koordinator) oder liegt sie
// außerhalb von MinEmptyTimeoutS–MaxEmptyTimeoutS, nimmt der Host 10
// Minuten.
type HostSettings struct {
	Properties        map[string]string `json:"properties"`
	Whitelist         []Player          `json:"whitelist"`
	Ops               []Player          `json:"ops"`
	SnapshotIntervalS int               `json:"snapshot_interval_s,omitempty"`
	EmptyTimeoutS     int               `json:"empty_timeout_s,omitempty"`
	// Chat: Chat-Einstellung der Zuschlags-Welt. nil (älterer Koordinator):
	// Der Host lässt die Konfig-Datei der Chatverlauf-Mod unberührt.
	Chat *ChatSettings `json:"chat,omitempty"`
	// Bans: gebannte Spieler (Reiter „Server“, server.go). Der Host schreibt
	// banned-players.json bei jedem Start ganz aus dieser Liste (fehlt sie:
	// leer) und gleicht sie zur Laufzeit an wie Whitelist und Ops.
	Bans []Player `json:"bans,omitempty"`
}

// Erlaubter Abstand der Zwischenstände in Sekunden (1–30 Minuten).
const (
	MinSnapshotIntervalS = 60
	MaxSnapshotIntervalS = 1800
)

// Erlaubte Leerlauf-Frist in Sekunden (1–60 Minuten).
const (
	MinEmptyTimeoutS = 60
	MaxEmptyTimeoutS = 3600
)

// Player ist ein Minecraft-Spieler (UUID mit Bindestrichen).
type Player struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// Manifest ist das Versions-Manifest: was der Host braucht und in welcher
// Version gehostet wird.
type Manifest struct {
	MinecraftVersion string     `json:"minecraft_version" yaml:"minecraft_version"`
	Java             Artifact   `json:"java" yaml:"java"`
	FabricServer     Artifact   `json:"fabric_server" yaml:"fabric_server"`
	Tunnel           Artifact   `json:"tunnel" yaml:"tunnel"`
	Mods             []Artifact `json:"mods" yaml:"mods"`
	// Configs sind Konfigdateien für den Server-Ordner (optional), siehe
	// ConfigFile.
	Configs []ConfigFile `json:"configs,omitempty" yaml:"configs,omitempty"`
	// Starter ist die aktuelle Version des Starters (Selbst-Update); nil:
	// keine. Der Koordinator liefert den Eintrag nur aus, wenn er beim
	// Start oder Neuladen die Datei gefunden und den Hash geprüft hat.
	Starter *StarterRelease `json:"starter,omitempty" yaml:"starter,omitempty"`
	// ClientMods ist der Katalog der Client-Mods (optional), siehe ClientMod.
	// Ein Koordinator ohne diesen Abschnitt lehnt ein Manifest damit ab
	// (unbekanntes Feld): erst den Koordinator aktualisieren, dann das
	// Manifest. Ohne Abschnitt benutzt der Starter seinen eingebauten
	// Katalog.
	ClientMods []ClientMod `json:"client_mods,omitempty" yaml:"client_mods,omitempty"`
}

// StarterRelease nennt eine Release-Version des Starters (wanderwelt.exe).
// Version: "MAJOR.MINOR.PATCH" (ein "v" davor ist erlaubt). URL: nur
// "wanderwelt:<datei>" – der Starter lädt sich nur über den angemeldeten
// Koordinator-Client. SHA256: Hex (auch als "sha256:<hex>"). Size: Bytes,
// 0 unbekannt.
type StarterRelease struct {
	Version string `json:"version" yaml:"version"`
	URL     string `json:"url" yaml:"url"`
	SHA256  string `json:"sha256" yaml:"sha256"`
	Size    int64  `json:"size,omitempty" yaml:"size,omitempty"`
	// Ab (optional): nicht vor dieser Zeit aktualisieren (der Admin gibt ein
	// Update etwa erst nachts frei); fehlt: sofort. Starter vor dieser
	// Erweiterung ignorieren es und aktualisieren sich wie bisher.
	Ab time.Time `json:"ab,omitzero" yaml:"ab,omitempty"`
}

// Artifact ist eine Datei zum Herunterladen. Hash hat die Form
// "sha256:<hex>" oder "sha512:<hex>".
type Artifact struct {
	Name     string `json:"name" yaml:"name"`
	URL      string `json:"url" yaml:"url"`
	Hash     string `json:"hash" yaml:"hash"`
	Optional bool   `json:"optional,omitempty" yaml:"optional,omitempty"`
}

// Profile ist das Leistungsprofil eines PCs.
//
// Dauerbetrieb: Dieser PC hostet von selbst, sobald niemand hostet, und
// seine Sitzung endet nicht mangels Spielern – nur, solange er am Netz
// hängt (ein Notebook auf Akku hostet normal). Standard aus.
type Profile struct {
	XmxMB              int  `json:"xmx_mb" yaml:"xmx_mb"`
	ViewDistance       int  `json:"view_distance" yaml:"view_distance"`
	SimulationDistance int  `json:"simulation_distance" yaml:"simulation_distance"`
	C2ME               bool `json:"c2me" yaml:"c2me"`
	C2METhreads        int  `json:"c2me_threads" yaml:"c2me_threads"`
	Dauerbetrieb       bool `json:"dauerbetrieb,omitempty" yaml:"dauerbetrieb,omitempty"`
	// KeineUebernahme: Dieser PC darf das Hosten nicht übernehmen (Häkchen
	// „Darf das Hosten übernehmen“ aus). Standard aus.
	KeineUebernahme bool `json:"keine_uebernahme,omitempty" yaml:"keine_uebernahme,omitempty"`
}

// --- Stände-Liste, Zurückholen, Mitglieder (Fenster) ---

// GenRef bezeichnet eine Generation einer Welt.
type GenRef struct {
	WorldID string `json:"world_id"`
	Number  int64  `json:"number"`
}

// GenerationInfo beschreibt einen Stand in der Stände-Liste.
type GenerationInfo struct {
	WorldID          string    `json:"world_id"`
	Number           int64     `json:"number"`
	Created          time.Time `json:"created"`
	HostName         string    `json:"host_name"` // Minecraft-Name, "" wenn unbekannt
	Players          []string  `json:"players,omitempty"`
	Size             int64     `json:"size"`
	MinecraftVersion string    `json:"minecraft_version"`
	RestoredFrom     *GenRef   `json:"restored_from,omitempty"`
}

// WorldInfo ist eine Welt mit ihren Ständen.
type WorldInfo struct {
	WorldID     string           `json:"world_id"`
	Active      bool             `json:"active"`
	Generations []GenerationInfo `json:"generations"` // neueste zuerst
	// GroupWorld und GroupName: die Welt der Gruppe, zu der diese
	// Weltkennung gehört (auch als Archiv; leer, wenn unbekannt).
	GroupWorld string `json:"group_world,omitempty"`
	GroupName  string `json:"group_name,omitempty"`
}

// GenerationsResponse ist die Antwort auf GET /v1/generations.
type GenerationsResponse struct {
	Worlds  []WorldInfo  `json:"worlds"` // aktive zuerst, dann Archive neueste zuerst
	Storage *StorageInfo `json:"storage,omitempty"`
}

// StorageInfo beschreibt die Belegung des Speichers.
type StorageInfo struct {
	UsedBytes     int64 `json:"used_bytes"`      // Blobs aller behaltenen Stände, jeder einmal gezählt
	BudgetBytes   int64 `json:"budget_bytes"`    // wirksames Budget (Überlagerung oder storage_budget)
	DiskFreeBytes int64 `json:"disk_free_bytes"` // frei auf dem Dateisystem von data_dir
	OverBudget    bool  `json:"over_budget"`     // trotz Aufräumen über dem Budget
}

// BudgetRequest setzt das Speicherbudget.
type BudgetRequest struct {
	BudgetBytes int64 `json:"budget_bytes"`
}

// RestoreRequest: Ein Admin holt einen Stand zurück.
type RestoreRequest struct {
	WorldID string `json:"world_id"`
	Number  int64  `json:"number"`
}

// RestoreNotice beschreibt ein ausstehendes Zurückholen (Ansage beim Host,
// Anzeige im Status).
type RestoreNotice struct {
	By            string    `json:"by"` // Minecraft-Name des Admins
	Target        GenRef    `json:"target"`
	TargetCreated time.Time `json:"target_created"`
	RequestedAt   time.Time `json:"requested_at"`
	DelayS        int       `json:"delay_s"` // 30
}

// RestoreResponse ist die Antwort auf RestoreRequest: sofort angewandt
// (New ist der neue Head) oder ausstehend, bis der Host endet.
type RestoreResponse struct {
	Applied bool    `json:"applied"`
	Pending bool    `json:"pending"`
	New     *GenRef `json:"new,omitempty"`
}

// HeartbeatResponse ist die Antwort auf ein Lebenszeichen; Restore ist ein
// ausstehendes Zurückholen, das der Host ansagen soll.
type HeartbeatResponse struct {
	Restore *RestoreNotice `json:"restore,omitempty"`
	// Handover: laufende Übergabe, für den alten Host.
	Handover *HandoverState `json:"handover,omitempty"`
	// Maintenance: Wartung am Server; der Host sagt sie an und stoppt zu
	// StopAt sauber (Schluss-Stand, Zuschlag zurück), ohne Übergabe.
	Maintenance *Maintenance `json:"maintenance,omitempty"`
	// MainPort: der neue Host soll jetzt auch den Haupt-Port öffnen.
	MainPort bool `json:"main_port,omitempty"`
	// EndingOK: Der Koordinator kennt HeartbeatRequest.Ending; erst dann
	// sendet der Starter es.
	EndingOK bool `json:"ending_ok,omitempty"`
	// MembersVersion ändert sich, wenn Mitglieder oder Rollen sich ändern
	// (Neuladen, Rollen-Umschalten); der Host holt dann die Host-Einstellungen
	// neu und gleicht Whitelist und Ops des laufenden Servers an. 0: unbekannt.
	MembersVersion int64 `json:"members_version,omitempty"`
	// LanOK: Der Koordinator kennt HeartbeatRequest.LanAddress; erst dann
	// sendet der Starter sie.
	LanOK bool `json:"lan_ok,omitempty"`
	// LanPlayers: Minecraft-Namen der Mitglieder, die sich zuletzt als im
	// selben Netz wie der Host gemeldet haben (POST /v1/lan/reachable,
	// frisch, sortiert); der Host leitet sie per /transfer um.
	LanPlayers []string `json:"lan_players,omitempty"`
}

// MemberInfo ist ein Mitglied in der Mitgliederliste (nur für Admins).
//
// Datenschutz: Auch Admins sehen die E-Mail-Adresse anderer nicht. ID ist die
// pseudonyme Kennung (Schlüssel für Rollen und Namen ändern). Email enthält
// nur in der eigenen Zeile die echte Adresse; in fremden Zeilen steht dort die
// Kennung (kein „@“), damit ältere Starter, die „email“ als Schlüssel in den
// Pfad setzen, weiter funktionieren. Neue Starter nehmen Key().
type MemberInfo struct {
	Email         string `json:"email,omitempty"`
	ID            string `json:"id,omitempty"`
	MinecraftName string `json:"minecraft_name"`
	Admin         bool   `json:"admin"`
	Op            bool   `json:"op"`
	Online        bool   `json:"online"`
}

// RoleRequest setzt Admin- und Op-Recht eines Mitglieds.
// MinecraftNameRequest setzt den Minecraft-Namen eines Mitglieds: das
// Mitglied selbst einmal, solange noch keiner eingetragen ist
// (POST /v1/me/minecraft), ein Admin jederzeit
// (PUT /v1/members/{email}/minecraft).
type MinecraftNameRequest struct {
	MinecraftName string `json:"minecraft_name"`
}

type RoleRequest struct {
	Admin bool `json:"admin"`
	Op    bool `json:"op"`
}

// Bereitschaft eines Starters (alle 5 s, solange er übernehmen darf).
type PresenceRequest struct {
	MachineID string `json:"machine_id"`
	Score     Score  `json:"score"`
	Joined    bool   `json:"joined,omitempty"` // spielt gerade mit (sonst untätiger Dauerbetrieb)
	// StarterVersion: Version des Starters (für die Gesundheit der Admins).
	StarterVersion string `json:"starter_version,omitempty"`
}
type PresenceResponse struct {
	Handover *HandoverOffer `json:"handover,omitempty"`
}

// Angebot an den neuen Host: wie eine Play-Antwort mit Rolle host.
type HandoverOffer struct {
	HandoverID       int64    `json:"handover_id"`
	LeaseID          int64    `json:"lease_id"`
	WorldID          string   `json:"world_id"`
	GroupWorld       string   `json:"group_world,omitempty"` // Welt der Gruppe, die übergeben wird
	HeadGeneration   int64    `json:"head_generation"`
	Port             int      `json:"port"` // Ersatz-Port für die übergebenen Spieler
	From             HostInfo `json:"from"`
	MinecraftAddress string   `json:"minecraft_address"`
}

type HandoverStartRequest struct {
	LeaseID   int64  `json:"lease_id"`
	MachineID string `json:"machine_id"`
}

type HandoverStartResponse struct {
	HandoverID int64    `json:"handover_id"`
	To         HostInfo `json:"to"`
}

type HandoverReadyRequest struct {
	HandoverID int64  `json:"handover_id"`
	LeaseID    int64  `json:"lease_id"`
	MachineID  string `json:"machine_id"`
	WorldID    string `json:"world_id"`
	Generation int64  `json:"generation"`
}

// HandoverAbortRequest: Der alte Host bricht seine Übergabe vor dem
// gelungenen Commit ab (POST /v1/handover/abort) und hostet weiter.
type HandoverAbortRequest struct {
	HandoverID int64  `json:"handover_id"`
	LeaseID    int64  `json:"lease_id"`
	MachineID  string `json:"machine_id"`
}

// Werte von HandoverState.State.
const (
	HandoverPreparing = "vorbereitung" // alter Host speichert und lädt hoch
	HandoverStarting  = "start"        // neuer Host startet
	HandoverReady     = "bereit"       // neuer Host bereit: Spieler schicken
	HandoverFailed    = "gescheitert"
)

// HandoverState ist der Stand einer Host-Übergabe.
type HandoverState struct {
	HandoverID int64    `json:"handover_id"`
	State      string   `json:"state"`
	Address    string   `json:"address,omitempty"` // host:port, bei "bereit"
	Reason     string   `json:"reason,omitempty"`
	To         HostInfo `json:"to"`
}

// Beitrittsanfragen (internal/koord/server/join.go). Ein Konto, das tunneld
// kennt, aber nicht in der Mitgliederliste steht, darf nur POST und GET
// /v1/join; alle anderen Endpunkte antworten ihm mit 403.

// Zustände einer Beitrittsanfrage (JoinStatus.State).
const (
	JoinNone     = "keine"      // noch keine Anfrage gestellt
	JoinOpen     = "offen"      // wartet auf einen Admin
	JoinAccepted = "angenommen" // das Konto ist Mitglied
	JoinDeclined = "abgelehnt"  // frühestens nach JoinRetryAfter wieder anfragen
)

// JoinRetryAfter ist die Wartezeit nach einer Ablehnung, bevor das Konto
// erneut anfragen darf.
const JoinRetryAfter = 24 * time.Hour

// MaxOpenJoins ist die Höchstzahl offener Beitrittsanfragen insgesamt.
const MaxOpenJoins = 50

// JoinRequest ist die Beitrittsanfrage eines Nicht-Mitglieds
// (POST /v1/join): sein Minecraft-Name. Antwort ist JoinStatus (201).
// Fehler: 400 ungültiger oder bei Mojang unbekannter Name, 409 der Name
// gehört schon einem Mitglied oder ist angefragt oder das Konto ist schon
// Mitglied, 429 schon eine offene Anfrage, 50 offene insgesamt oder weniger
// als 24 h seit einer Ablehnung, 503 Mojang
// nicht erreichbar.
type JoinRequest struct {
	MinecraftName string `json:"minecraft_name"`
}

// JoinStatus ist der Stand der eigenen Anfrage (GET /v1/join, auch für
// Mitglieder: dann "angenommen"). Since ist der Zeitpunkt der Anfrage
// (offen), der Ablehnung (abgelehnt) bzw. der Annahme (angenommen, falls
// bekannt); bei "keine" nicht gesetzt.
type JoinStatus struct {
	State string    `json:"state"`
	Since time.Time `json:"since,omitzero"`
}

// JoinRequestInfo ist eine offene Beitrittsanfrage (GET /v1/join-requests,
// nur Admins, älteste zuerst). Annehmen und Ablehnen:
// POST /v1/join-requests/{email}/accept bzw. /decline (Antwort 204; 404 keine
// offene Anfrage dieses Kontos, 409 der Name ist inzwischen vergeben).
//
// Datenschutz wie MemberInfo: ID ist die Kennung; Email trägt bei fremden
// Konten dieselbe Kennung (nie die Adresse), nur für ältere Starter. An der
// Stelle {email} der Pfade gilt auch die Kennung.
type JoinRequestInfo struct {
	Email         string    `json:"email,omitempty"`
	ID            string    `json:"id,omitempty"`
	MinecraftName string    `json:"minecraft_name"`
	Requested     time.Time `json:"requested"`
}

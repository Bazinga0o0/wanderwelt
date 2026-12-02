GO ?= go
BIN := bin
GORELEASER := $(GO) run github.com/goreleaser/goreleaser/v2@v2.20.2

.PHONY: build test release-check snapshot changelog-check

# Entwicklungsstände tragen die Commit-Kurzform (mit -dirty bei offenen
# Änderungen), nie eine Version aus einem Tag: Die vergibt nur GoReleaser
# beim Release (siehe README „Releases“). --exclude='*' lässt jeden Tag
# außer Acht, --always nimmt dann den Commit.
VERSION ?= $(shell git describe --always --dirty --exclude='*' 2>/dev/null || echo dev)

# Koordinator für das eigene System, Starter immer für Windows – als
# GUI-Programm (-H=windowsgui: kein Konsolenfenster beim Tray; die
# Unterbefehle hängen sich an die Konsole des Aufrufers).
build:
	$(GO) build -o $(BIN)/wanderwelt-koordinator ./cmd/wanderwelt-koordinator
	GOOS=windows $(GO) build -ldflags "-H=windowsgui -X main.version=$(VERSION)" -o $(BIN)/wanderwelt.exe ./cmd/wanderwelt

test:
	$(GO) test ./...

# .goreleaser.yaml prüfen.
release-check:
	$(GORELEASER) check

# Steht die Version, die getaggt werden soll, als neueste im Changelog des
# Starters? make changelog-check VERSION_TAG=0.5.0
changelog-check:
	@test -n "$(VERSION_TAG)" || { echo "VERSION_TAG=<x.y.z> fehlt" >&2; exit 2; }
	WANDERWELT_RELEASE_VERSION=$(VERSION_TAG) $(GO) test -count=1 -run 'TestReleaseVersionImChangelog|TestEingebauteDateiIstGueltig' ./internal/starter/changelog

# Alle Release-Archive nach dist/ bauen, ohne etwas hochzuladen.
snapshot:
	$(GORELEASER) release --snapshot --clean

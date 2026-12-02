package modlib

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Bazinga0o0/wanderwelt/internal/api"
)

// Holer liefert die Bytes eines Katalogeintrags. Die Größe ist -1, wenn
// unbekannt. Der Holer prüft nur die Quelle (Schema, Host); Hash, Größe und
// Inhalt prüft modlib danach. Ein Fehler, den ein neuer Versuch nicht behebt
// (404, 403), kommt über Dauerhaft.
type Holer interface {
	Hole(ctx context.Context, m api.ClientMod) (io.ReadCloser, int64, error)
}

// KoordQuelle liefert Artefakte vom angemeldeten Koordinator (der Client des
// Starters, GET /v1/artifacts/<name>).
type KoordQuelle interface {
	Artifact(ctx context.Context, name string) (io.ReadCloser, int64, error)
}

// HolerFunc macht aus einer Funktion einen Holer.
type HolerFunc func(ctx context.Context, m api.ClientMod) (io.ReadCloser, int64, error)

func (f HolerFunc) Hole(ctx context.Context, m api.ClientMod) (io.ReadCloser, int64, error) {
	return f(ctx, m)
}

// StandardHoler holt wanderwelt:<datei> über koord (nil: solche Einträge
// scheitern) und https://cdn.modrinth.com/… über client (nil: ein Client mit
// den Standardfristen). Andere Hosts, andere Schemas und Umleitungen auf
// andere Hosts lehnt er ab.
func StandardHoler(koord KoordQuelle, client *http.Client) Holer {
	return &standardHoler{koord: koord, hc: client}
}

type standardHoler struct {
	koord KoordQuelle
	hc    *http.Client
}

func (h *standardHoler) client() *http.Client {
	if h.hc != nil {
		return h.hc
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: tr, CheckRedirect: nurModrinth}
}

// nurModrinth lässt Umleitungen nur innerhalb von https://cdn.modrinth.com zu.
func nurModrinth(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("zu viele Umleitungen")
	}
	if req.URL.Scheme != "https" || req.URL.Host != api.ModrinthCDN {
		return fmt.Errorf("Umleitung auf %s nicht erlaubt", req.URL.Redacted())
	}
	return nil
}

func (h *standardHoler) Hole(ctx context.Context, m api.ClientMod) (io.ReadCloser, int64, error) {
	if name, ok := strings.CutPrefix(m.URL, "wanderwelt:"); ok {
		if h.koord == nil {
			return nil, 0, Dauerhaft(errors.New("kein Koordinator verbunden"))
		}
		if !api.ValidArtifactFileName(name) {
			return nil, 0, Dauerhaft(fmt.Errorf("url %q nicht erlaubt", m.URL))
		}
		return h.koord.Artifact(ctx, name)
	}
	// https: erneute Prüfung (der Katalog wurde schon geprüft; hier gilt sie
	// für alles, was je an dieser Stelle ankommt).
	if _, err := api.ClientModDatei(m); err != nil {
		return nil, 0, Dauerhaft(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return nil, 0, Dauerhaft(err)
	}
	req.Header.Set("User-Agent", "wanderwelt-starter")
	resp, err := h.client().Do(req)
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		err := fmt.Errorf("%s: HTTP %s", m.Name, resp.Status)
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests {
			return nil, 0, Dauerhaft(err)
		}
		return nil, 0, err
	}
	return resp.Body, resp.ContentLength, nil
}

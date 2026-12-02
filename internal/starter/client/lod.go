package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// ErrLodPfad: Lod reicht nur die LOD-Endpunkte durch.
var ErrLodPfad = errors.New("kein LOD-Endpunkt")

// Lod ruft einen LOD-Endpunkt des Koordinators auf (GET oder HEAD auf
// /v1/lod/stand oder /v1/lod/region/...) mit der Anmeldung dieses Clients und
// liefert die Antwort ROH zurück: jeder Status (auch Fehler), Körper offen
// (der Aufrufer schließt ihn und streamt ihn selbst). Keine Gesamtzeit
// (große Regionen), nur ctx und der Antwortkopf-Timeout des Transports;
// Umleitungen werden nicht verfolgt; die Antwort wird nicht entpackt.
// Nur dafür gedacht, Anfragen der LOD-Mod weiterzureichen (lodproxy).
func (c *Client) Lod(ctx context.Context, method, path string, query url.Values) (*http.Response, error) {
	if method != http.MethodGet && method != http.MethodHead {
		return nil, ErrLodPfad
	}
	if path != "/v1/lod/stand" && !strings.HasPrefix(path, "/v1/lod/region/") {
		return nil, ErrLodPfad
	}
	target := path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := c.newRequest(ctx, method, target, nil)
	if err != nil {
		return nil, err
	}
	// "identity": der Transport entpackt sonst selbst und kennt dann die
	// Länge nicht mehr.
	req.Header.Set("Accept-Encoding", "identity")
	hc := *c.http
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return hc.Do(req)
}

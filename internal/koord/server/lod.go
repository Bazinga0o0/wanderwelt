package server

// LOD-Dienst (lodsync): Die Endpunkte liefern Chunks der Oberwelt aus dem
// neuesten Stand für ferne LODs (nur Mitglieder, wie alles unter /v1 außer dem
// Beitritt; die Mitgliedschaft prüft ServeHTTP, ein Gast oder eine Anfrage ohne
// Identität erreicht nie den Dienst und nie den Cache). Zusammensetzen, Cache
// und Auslieferung stehen im Paket lod; hier hängen nur Weiche, Welt und die
// Begrenzung je Konto daran.
//
//	GET /v1/lod/stand[?welt=<id>]
//	GET /v1/lod/region/{x}/{z}[?since=<unix-sekunden>][&welt=<id>]

import (
	"net/http"
	"strings"

	"github.com/Bazinga0o0/wanderwelt/internal/koord/lod"
)

// UseLod hängt den LOD-Dienst an (vor dem ersten Aufruf); ohne ihn antworten
// die LOD-Endpunkte 404.
func (s *Server) UseLod(d *lod.Dienst) { s.lod = d }

// lodWelt prüft den Dienst und die Welt (Abfrageparameter welt, Kennung der
// Welt der Gruppe; ohne: die erste); false: schon beantwortet.
func (s *Server) lodWelt(w http.ResponseWriter, r *http.Request) (welt string, ok bool) {
	if s.lod == nil {
		writeError(w, http.StatusNotFound, "der LOD-Dienst ist auf diesem Koordinator nicht eingerichtet")
		return "", false
	}
	vals := r.URL.Query()["welt"]
	if len(vals) == 0 {
		return "", true
	}
	if len(vals) > 1 || vals[0] == "" {
		writeError(w, http.StatusBadRequest, "ungültige Welt")
		return "", false
	}
	welt = vals[0]
	if e, found := s.st.GroupWorld(welt); !found || e.ID != welt {
		writeError(w, http.StatusNotFound, "diese Welt gibt es nicht (mehr)")
		return "", false
	}
	return welt, true
}

func (s *Server) handleLodStand(w http.ResponseWriter, r *http.Request) {
	if welt, ok := s.lodWelt(w, r); ok {
		s.lod.Stand(w, r, welt)
	}
}

func (s *Server) handleLodRegion(w http.ResponseWriter, r *http.Request) {
	if welt, ok := s.lodWelt(w, r); ok {
		// Begrenzt wird je Konto (kleingeschrieben wie bei den Mitgliedern); in
		// Logs steht es nie.
		konto := strings.ToLower(identityOf(r).member.Email)
		s.lod.Region(w, r, welt, r.PathValue("x"), r.PathValue("z"), konto)
	}
}

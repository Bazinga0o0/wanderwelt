package lod

import "sync"

// begrenzer zählt die gleichzeitigen Regions-Antworten: insgesamt höchstens
// gesamt, je Konto höchstens jeKonto. Ein Platz wird nur belegt, nie
// abgewartet (der Aufrufer antwortet sonst 429).
type begrenzer struct {
	mu        sync.Mutex
	gesamt    int
	jeKonto   int
	laufend   int
	nachKonto map[string]int
}

func newBegrenzer(gesamt, jeKonto int) *begrenzer {
	return &begrenzer{gesamt: gesamt, jeKonto: jeKonto, nachKonto: map[string]int{}}
}

// nimm belegt einen Platz für konto; frei gibt ihn zurück (genau einmal rufen).
func (b *begrenzer) nimm(konto string) (frei func(), ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.laufend >= b.gesamt || b.nachKonto[konto] >= b.jeKonto {
		return nil, false
	}
	b.laufend++
	b.nachKonto[konto]++
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.laufend--
			if b.nachKonto[konto]--; b.nachKonto[konto] <= 0 {
				delete(b.nachKonto, konto)
			}
		})
	}, true
}

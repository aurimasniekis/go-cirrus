package builtin

import (
	"slices"
	"testing"

	"github.com/aurimasniekis/go-cirrus/internal/provider/providertest"
)

func TestContract(t *testing.T) {
	for _, a := range Adapters() {
		t.Run(a.Info().Type, func(t *testing.T) { providertest.Contract(t, a) })
	}
}

func TestSeededAreRegistered(t *testing.T) {
	r := Registry()
	for _, typ := range Seeded() {
		a, ok := r.Get(typ)
		if !ok {
			t.Fatalf("%s is seeded but not registered", typ)
		}
		if a.Info().Credentials == "required" {
			t.Errorf("%s needs a key and cannot be seeded", typ)
		}
	}
	if slices.Contains(Seeded(), "met_norway") {
		t.Error("MET Norway's terms must be accepted by a person before it is used")
	}
}

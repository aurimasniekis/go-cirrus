// Package builtin lists the provider adapters compiled into Cirrus.
//
// To add a provider, write an adapter package under internal/provider (see
// docs/providers.md, "Adding a provider"), append it to Adapters, and run
// the tests: TestContract checks every adapter listed here against the rules
// all adapters must follow. Several instances of one adapter can be
// configured (two Open-Meteo instances with different models, say); each
// instance is a row of the providers table, not a new adapter.
package builtin

import (
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/meteoalarm"
	"github.com/aurimasniekis/go-cirrus/internal/provider/meteolt"
	"github.com/aurimasniekis/go-cirrus/internal/provider/metno"
	"github.com/aurimasniekis/go-cirrus/internal/provider/openmeteo"
	"github.com/aurimasniekis/go-cirrus/internal/provider/vialietuva"
)

// Adapters are the compiled-in adapters.
func Adapters() []provider.Adapter {
	return []provider.Adapter{
		openmeteo.Adapter{},
		meteolt.Adapter{},
		metno.Adapter{},
		meteoalarm.Adapter{},
		vialietuva.Adapter{},
	}
}

// Registry returns a registry of the compiled-in adapters.
func Registry() *provider.Registry { return provider.NewRegistry(Adapters()...) }

// Seeded are the adapter types a new installation gets an instance of: they
// need no key and no acceptance of terms by a person. MET Norway is left
// out because its terms must be accepted by the operator first.
func Seeded() []string {
	return []string{openmeteo.Type, meteolt.Type, meteoalarm.Type, vialietuva.Type}
}

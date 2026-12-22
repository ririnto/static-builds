//go:build ignore

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noContinue(m dsl.Matcher) {
	m.Match("continue", "continue $label").Report("Use a guard around the loop body instead of continue")
}

func useCollectionValues(m dsl.Matcher) {
	m.Match(`for _, $value := range $collection { $*body }`).
		Where(m["collection"].Type.Underlying().Is("[]$T")).
		Report("Use slices.Values to iterate over values without the index")
	m.Match(`for _, $value := range $collection { $*body }`).
		Where(m["collection"].Type.Underlying().Is("map[$K]$V")).
		Report("Use maps.Values to iterate over values without the key")
}

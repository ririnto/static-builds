//go:build ignore

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noContinue(m dsl.Matcher) {
	m.Match("continue", "continue $label").Report("Use a guard around the loop body instead of continue")
}

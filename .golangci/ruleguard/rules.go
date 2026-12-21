//go:build ignore

package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

func noContinue(m dsl.Matcher) {
	m.Match("continue", "continue $label").Report("Do not use continue; write the loop body as a positive condition")
}

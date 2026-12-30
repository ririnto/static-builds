# Release tag selection

A release tag must resolve to the unique target associated with its longest matching prefix.
A conflicting target with that same longest prefix must be rejected even when an earlier shorter prefix is unambiguous.
Selecting a shorter prefix or silently accepting a conflicting longest prefix can release the wrong build.

## Source correspondence

Last confirmed implementation commit: `994f4d6b18c5d3ce63d3a6b27ecb06773bf5ecbe`.

| Lean model | Production source |
| --- | --- |
| `select` | [Metadata.TargetFromTag](../../../../../internal/metadata/parser.go) updates `best` and `ambiguous` while iterating matching prefixes. |
| `valid` | The chosen target belongs to the matching candidates, its prefix length is maximal, and the ambiguity flag holds exactly when a different target name has that same length. |
| `longest_prefix_contract` | The invariant holds after folding any finite sequence of matching candidates. |

The [proof](../../assets/tag-selection/TagSelection.lean) treats the filtered candidate list as ordered target names and natural-number byte lengths.
Go supplies the nonempty, dash-delimited prefix match before the modeled fold.
The proof covers arbitrary finite matching lists and length values, but it does not prove Go's string prefix predicate, JSON parsing, canonical version or suffix checking, or the entire release workflow.
The implementation also preserves the first matching target when equal-length candidates have the same name.
The [actual Go replay](../../../../../internal/metadata/parser_test.go) enumerates 1,555 ordered candidate lists of lengths zero through four with matching, overlapping, tied and nonmatching prefixes.
It compares the production return and error to an independent stable length-sorted oracle, including first-target identity and ambiguous rejection.

## Run and maintain

Run `pnpm --filter @static-builds/formal-verification check:tag-selection` from the repository root.
The Lean kernel checks with warnings treated as errors and the Go replay exercises the production parser.
An unavailable tool is not a successful proof.

In disposable copies, retain the shorter selection when a longer prefix arrives, preserve an old ambiguity after a longer prefix arrives, or ignore a distinct equal-length name.
Each mutation must fail the Lean proof and the actual Go replay.
Restore the source and rerun.
Reconcile the source mapping and callers against the recorded implementation commit before accepting a change.
Advance correspondence only after the proof, real replay, and negative controls pass.

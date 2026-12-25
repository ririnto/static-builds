------------------------- MODULE MetadataUpdate -------------------------
EXTENDS Json, FiniteSets, Sequences

Old == "3.4.8"
New == "3.4.9"
Both == <<"first", "second">>
Pins == {<<a, b>> : a \in {Old, New}, b \in {Old, New}}
Inputs == [before : Pins,
           targets : {<<>>, <<"first">>, <<"second">>, Both},
           evidence : {"matched", "wrongArchive", "malformed"},
           write : BOOLEAN]

Observations == JsonDeserialize("observations.json")
Runs == {Observations[i] : i \in DOMAIN Observations}
Complete == /\ {r.input : r \in Runs} = Inputs
            /\ Len(Observations) = Cardinality(Inputs)
ASSUME Complete

VARIABLES pins, last

\* Reaching two new pins requires a successful update before a retry.
Init == /\ pins \in Pins \ {<<New, New>>}
        /\ last = {}

Apply(r) == /\ r.input.before = pins
            /\ pins' = r.after
            /\ last' = {r}

Next == \E r \in Runs : Apply(r)

Reviewed(input) == /\ input.before = <<Old, Old>>
                   /\ input.targets = Both
                   /\ input.evidence = "matched"

Decision == \A r \in last : r.status = (IF Reviewed(r.input) THEN 0 ELSE 1)
AllOrNothing == \A r \in last :
    pins = (IF r.input.write /\ Reviewed(r.input) THEN <<New, New>> ELSE r.input.before)
=========================================================================

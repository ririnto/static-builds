namespace TagSelection

structure Candidate where
  name : String
  prefixLength : Nat

abbrev Selection := Option (Candidate × Bool)

def select (state : Selection) (candidate : Candidate) : Selection :=
  match state with
  | none => some (candidate, false)
  | some (best, ambiguous) =>
      if best.prefixLength < candidate.prefixLength then some (candidate, false)
      else if candidate.prefixLength = best.prefixLength ∧ candidate.name ≠ best.name
        then some (best, true)
      else some (best, ambiguous)

def valid (seen : List Candidate) (state : Selection) : Prop :=
  match state with
  | none => seen = []
  | some (best, ambiguous) =>
      best ∈ seen ∧
      (∀ c ∈ seen, c.prefixLength ≤ best.prefixLength) ∧
      (ambiguous = true ↔ ∃ c ∈ seen, c.prefixLength = best.prefixLength ∧ c.name ≠ best.name)

theorem select_valid (seen : List Candidate) (state : Selection) (candidate : Candidate)
    (h : valid seen state) : valid (seen ++ [candidate]) (select state candidate) := by
  cases state with
  | none =>
    simp [valid] at h
    subst seen
    simp [valid, select]
  | some pair =>
    obtain ⟨best, ambiguous⟩ := pair
    obtain ⟨member, bound, ambiguity⟩ := h
    by_cases longer : best.prefixLength < candidate.prefixLength
    · have update : select (some (best, ambiguous)) candidate = some (candidate, false) := by
        simp [select, longer]
      rw [update]
      change candidate ∈ seen ++ [candidate] ∧
        (∀ c ∈ seen ++ [candidate], c.prefixLength ≤ candidate.prefixLength) ∧
        (false = true ↔ ∃ c ∈ seen ++ [candidate], c.prefixLength = candidate.prefixLength ∧ c.name ≠ candidate.name)
      refine ⟨by simp, ?_, ?_⟩
      · intro c hc
        simp only [List.mem_append, List.mem_singleton] at hc
        rcases hc with hc | rfl
        · exact Nat.le_trans (bound c hc) (Nat.le_of_lt longer)
        · exact Nat.le_refl _
      · constructor
        · intro hf
          contradiction
        · rintro ⟨c, hc, he, hn⟩
          simp only [List.mem_append, List.mem_singleton] at hc
          rcases hc with hc | rfl
          · have le := bound c hc
            omega
          · exact False.elim (hn rfl)
    · have le : candidate.prefixLength ≤ best.prefixLength := by omega
      have bound' : ∀ c ∈ seen ++ [candidate], c.prefixLength ≤ best.prefixLength := by
        intro c hc
        simp only [List.mem_append, List.mem_singleton] at hc
        rcases hc with hc | rfl
        · exact bound c hc
        · exact le
      by_cases tie : candidate.prefixLength = best.prefixLength ∧ candidate.name ≠ best.name
      · have update : select (some (best, ambiguous)) candidate = some (best, true) := by
          simp [select, tie]
        rw [update]
        change best ∈ seen ++ [candidate] ∧
          (∀ c ∈ seen ++ [candidate], c.prefixLength ≤ best.prefixLength) ∧
          (true = true ↔ ∃ c ∈ seen ++ [candidate], c.prefixLength = best.prefixLength ∧ c.name ≠ best.name)
        exact ⟨by simp [member], bound', ⟨fun _ => ⟨candidate, by simp, tie.1, tie.2⟩, fun _ => rfl⟩⟩
      · have update : select (some (best, ambiguous)) candidate = some (best, ambiguous) := by
          simp [select, longer, tie]
        rw [update]
        change best ∈ seen ++ [candidate] ∧
          (∀ c ∈ seen ++ [candidate], c.prefixLength ≤ best.prefixLength) ∧
          (ambiguous = true ↔ ∃ c ∈ seen ++ [candidate], c.prefixLength = best.prefixLength ∧ c.name ≠ best.name)
        refine ⟨by simp [member], bound', ?_⟩
        rw [ambiguity]
        constructor
        · rintro ⟨c, hc, he, hn⟩
          exact ⟨c, by simp [hc], he, hn⟩
        · rintro ⟨c, hc, he, hn⟩
          simp only [List.mem_append, List.mem_singleton] at hc
          rcases hc with hc | rfl
          · exact ⟨c, hc, he, hn⟩
          · exact False.elim (tie ⟨he, hn⟩)

theorem fold_valid (remaining seen : List Candidate) (state : Selection)
    (h : valid seen state) : valid (seen ++ remaining) (remaining.foldl select state) := by
  induction remaining generalizing seen state with
  | nil => simpa using h
  | cons candidate rest ih =>
    simpa [List.foldl_cons, List.append_assoc] using
      ih (seen ++ [candidate]) (select state candidate) (select_valid seen state candidate h)

theorem longest_prefix_contract (candidates : List Candidate) :
    valid candidates (candidates.foldl select none) := by
  simpa using fold_valid candidates [] none rfl

#print axioms longest_prefix_contract

end TagSelection

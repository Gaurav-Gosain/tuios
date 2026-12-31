import GateSpec.Model

namespace GateSpec

theorem le_top (f : Ticket → Nat) {o : Ticket} : ∀ {w : List Ticket}, o ∈ w → f o ≤ top f w
  | [], h => by simp at h
  | a :: rest, h => by
    simp only [top]
    rcases List.mem_cons.mp h with rfl | h
    · exact Nat.le_max_left _ _
    · exact Nat.le_trans (le_top f h) (Nat.le_max_right _ _)

theorem top_attained (f : Ticket → Nat) : ∀ {w : List Ticket}, w ≠ [] → ∃ o ∈ w, f o = top f w
  | [a], _ => ⟨a, by simp, by simp [top]⟩
  | a :: b :: rest, _ => by
    obtain ⟨o, ho, e⟩ := top_attained f (w := b :: rest) (by simp)
    by_cases h : top f (b :: rest) ≤ f a
    · exact ⟨a, by simp, by rw [top]; exact (Nat.max_eq_left h).symm⟩
    · exact ⟨o, List.mem_cons_of_mem _ ho, by rw [top, e]; exact (Nat.max_eq_right (by omega)).symm⟩

theorem mem_crowded {p : Pool} {t o : Ticket} (h : o ∈ crowded p t) : o ∈ p.waiting := by
  unfold crowded at h
  split at h <;> exact (List.mem_filter.mp h).1

theorem mem_payers {p : Pool} {t o : Ticket} (h : o ∈ payers p t) : o ∈ p.waiting :=
  mem_crowded (List.mem_filter.mp h).1

theorem crowded_ne_nil {p : Pool} (t : Ticket) (h : p.waiting ≠ []) : crowded p t ≠ [] := by
  unfold crowded
  split
  · rename_i hn
    have : 0 < netN p.waiting t.net := by simp [near] at hn; exact hn.2
    obtain ⟨o, ho, e⟩ := List.countP_pos_iff.mp this
    exact List.ne_nil_of_mem (List.mem_filter.mpr ⟨ho, e⟩)
  · obtain ⟨o, ho, e⟩ := top_attained (share p) h
    exact List.ne_nil_of_mem (List.mem_filter.mpr ⟨ho, by simp [e]⟩)

theorem payers_ne_nil {p : Pool} (t : Ticket) (h : p.waiting ≠ []) : payers p t ≠ [] := by
  obtain ⟨o, ho, e⟩ := top_attained (fun o => weight p o.host) (crowded_ne_nil t h)
  exact List.ne_nil_of_mem (List.mem_filter.mpr ⟨ho, by simp [largest, e]⟩)

theorem anyOld_refuse {p : Pool} {now : Nat} (h : anyOld p now = .refuse) :
    ∀ o ∈ p.waiting, old now o = false := by
  unfold anyOld at h
  split at h
  · simp at h
  · rename_i hn
    intro o ho
    simpa using List.find?_eq_none.mp hn o ho

theorem anyOld_evict {p : Pool} {now : Nat} {v : Ticket} (h : anyOld p now = .evict v) :
    v ∈ p.waiting ∧ old now v = true := by
  unfold anyOld at h
  split at h
  · rename_i hn
    simp only [Choice.evict.injEq] at h
    subst h
    exact ⟨List.mem_of_find?_eq_some hn, List.find?_some hn⟩
  · simp at h

/-- Who is refused. Either the newcomer's own address holds all it may, or the
pool is full of connections that all still have their time, and no network
holds two places more than the newcomer's own. -/
theorem refused {p : Pool} {t : Ticket} {k now : Nat} (hp : 0 < p.max)
    (h : choose p t k now = .refuse) :
    k ≤ hostN p.waiting t.host ∨
      (p.max ≤ p.waiting.length ∧ (∀ o ∈ p.waiting, old now o = false) ∧
        ∀ o ∈ p.waiting, share p o ≤ netN p.waiting t.net + 1) := by
  unfold choose at h
  split at h
  · exact .inl (by assumption)
  · split at h
    · simp at h
    · rename_i _ hl
      have hw : p.waiting ≠ [] := by intro e; simp [e] at hl; omega
      have hc := payers_ne_nil t hw
      refine .inr ⟨by omega, ?_⟩
      split at h
      · split at h
        · simp at h
        · split at h
          · simp at h
          · rename_i hpush
            refine ⟨anyOld_refuse h, fun o ho => ?_⟩
            have := le_top (share p) ho
            simp [mayPush, free] at hpush
            omega
      · rename_i hn
        obtain ⟨a, ha⟩ := Option.isSome_iff_exists.mp (List.isSome_head?.mpr hc)
        exact (hn a _ ha (List.getLast?_eq_some_getLast hc)).elim

theorem nodup_of_netN : ∀ {w : List Ticket}, (∀ o ∈ w, netN w o.net ≤ 1) → (w.map (·.net)).Nodup
  | [], _ => by simp
  | a :: rest, h => by
    have ha := h a (by simp)
    simp only [netN, List.countP_cons, beq_self_eq_true, ite_true] at ha
    have h0 : rest.countP (·.net == a.net) = 0 := by omega
    rw [List.map_cons, List.nodup_cons]
    constructor
    · intro hm
      obtain ⟨b, hb, e⟩ := List.mem_map.mp hm
      have := List.countP_eq_zero.mp h0 b hb
      simp [e] at this
    · apply nodup_of_netN
      intro o ho
      have := h o (List.mem_cons_of_mem _ ho)
      simp only [netN, List.countP_cons] at this ⊢
      omega

/-- **A flood cannot keep a new network out cheaply.** A client whose network
holds no place, and whose address is below its limit, is refused only when
every place is held by a different network, and by a connection that is less
than four seconds old. -/
theorem flood_needs_a_network_per_place {p : Pool} {t : Ticket} {k now : Nat} (hp : 0 < p.max)
    (h : choose p t k now = .refuse) (hk : hostN p.waiting t.host < k) (hn : netN p.waiting t.net = 0) :
    p.max ≤ p.waiting.length ∧ (p.waiting.map (·.net)).Nodup ∧ ∀ o ∈ p.waiting, old now o = false := by
  rcases refused hp h with h | ⟨hl, ho, hs⟩
  · omega
  · refine ⟨hl, nodup_of_netN fun o hm => ?_, ho⟩
    have := hs o hm
    simp only [share, silentShare] at this
    omega

/-- Who pays. A connection that still has its time loses its place only when
its network is the most crowded one, or when it shares the newcomer's network
and its address holds more than the newcomer's address will. -/
theorem evicted {p : Pool} {t v : Ticket} {k now : Nat} (h : choose p t k now = .evict v)
    (hv : old now v = false) :
    v ∈ p.waiting ∧
      ((v.net = t.net ∧ weight p t.host + 1 < weight p v.host) ∨
        (netN p.waiting t.net + 1 < share p v ∧ ∀ o ∈ p.waiting, share p o ≤ share p v)) := by
  have anyCase : anyOld p now = .evict v → False := fun e => by
    have := (anyOld_evict e).2
    simp [hv] at this
  unfold choose at h
  split at h
  · split at h
    · split at h
      · rename_i ho
        simp only [Choice.evict.injEq] at h
        subst h
        simp [hv] at ho
      · simp at h
    · simp at h
  · split at h
    · simp at h
    · split at h
      · rename_i f l _ hl
        split at h
        · rename_i ho
          simp only [Choice.evict.injEq] at h
          subst h
          simp [hv] at ho
        · split at h
          · rename_i hpush
            simp only [Choice.evict.injEq] at h
            subst h
            have hm := List.mem_of_getLast? hl
            refine ⟨mem_payers hm, ?_⟩
            obtain ⟨hc, hw⟩ := List.mem_filter.mp hm
            simp only [beq_iff_eq] at hw
            by_cases hf : free p t = true
            · right
              simp only [crowded, near, hf, Bool.not_true, Bool.false_and, Bool.false_eq_true, ite_false] at hc
              have he := (List.mem_filter.mp hc).2
              simp only [beq_iff_eq] at he
              simp only [free, decide_eq_true_eq] at hf
              exact ⟨by omega, fun o ho => he ▸ le_top (share p) ho⟩
            · left
              simp only [mayPush, hf, Bool.false_or, Bool.and_eq_true, decide_eq_true_eq] at hpush
              simp only [crowded, hpush.1, ite_true] at hc
              have he := (List.mem_filter.mp hc).2
              simp only [beq_iff_eq] at he
              exact ⟨he, by omega⟩
          · exact (anyCase h).elim
      · exact (anyCase h).elim

/-- **Nobody pushes a lone client out.** A client that is alone in its network,
with fewer than four silent connections from its address, keeps its place for
four seconds, whatever arrives. -/
theorem lone_client_keeps_its_place {p : Pool} {t v : Ticket} {k now : Nat} (hv : old now v = false)
    (hn : netN p.waiting v.net = 1) (hh : hostN p.waiting v.host = 1) (hs : silentN p v.host < silentShare) :
    choose p t k now ≠ .evict v := by
  intro h
  simp only [silentShare] at hs
  rcases (evicted h hv).2 with ⟨_, hw⟩ | ⟨hw, _⟩
  · simp only [weight, hh, silentShare] at hw
    omega
  · simp only [share, hn, silentShare] at hw
    omega

theorem evicted_mem {p : Pool} {t v : Ticket} {k now : Nat} (h : choose p t k now = .evict v) :
    v ∈ p.waiting := by
  by_cases hv : old now v = false
  · exact (evicted h hv).1
  · unfold choose at h
    split at h
    · split at h
      · rename_i hf
        split at h
        · simp only [Choice.evict.injEq] at h
          subst h
          exact (List.mem_filter.mp (List.mem_of_head? hf)).1
        · simp at h
      · simp at h
    · split at h
      · simp at h
      · split at h
        · rename_i hf hl
          split at h
          · simp only [Choice.evict.injEq] at h
            subst h
            exact mem_payers (List.mem_of_head? hf)
          · split at h
            · simp only [Choice.evict.injEq] at h
              subst h
              exact mem_payers (List.mem_of_getLast? hl)
            · exact (anyOld_evict h).1
        · exact (anyOld_evict h).1

theorem insert_perm (t : Ticket) : ∀ w : List Ticket, (insert t w).Perm (t :: w)
  | [] => .refl _
  | o :: rest => by
    unfold insert
    split
    · exact .refl _
    · exact ((insert_perm t rest).cons o).trans (.swap t o rest)

/-- The pool never holds more connections than it may. -/
theorem give_keeps_the_limit {p : Pool} {t : Ticket} {k now : Nat}
    (h : p.waiting.length ≤ p.max) : (give p t k now).2.waiting.length ≤ p.max := by
  simp only [give]
  generalize hq : ({ p with silent := forgetSilent now p.silent } : Pool) = q
  have hw : q.waiting = p.waiting := by rw [← hq]
  have hm : q.max = p.max := by rw [← hq]
  rw [← hm] at h ⊢
  rw [← hw] at h
  cases hc : choose q t k now with
  | room =>
    have : q.waiting.length < q.max := by
      unfold choose at hc
      split at hc
      · split at hc
        · split at hc <;> simp at hc
        · simp at hc
      · split at hc
        · assumption
        · split at hc
          · split at hc
            · simp at hc
            · split at hc
              · simp at hc
              · unfold anyOld at hc; split at hc <;> simp at hc
          · unfold anyOld at hc; split at hc <;> simp at hc
    simp only [place, (insert_perm t _).length_eq, List.length_cons]
    omega
  | evict v =>
    have hv := evicted_mem hc
    have := List.length_pos_of_mem hv
    simp only [place, (insert_perm t _).length_eq, List.length_cons, List.length_erase_of_mem hv]
    omega
  | refuse => simp only [place]; omega

end GateSpec

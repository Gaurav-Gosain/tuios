/-!
The pool of `trp/transport/gate.go`: the places for connections that have not
proved a key. `give` decides who gets a place, and who pays for it when the
pool is full. Times are milliseconds.
-/
namespace GateSpec

/-- A waiting connection. `net` and `host` are its network and its address. -/
structure Ticket where
  id : Nat
  net : Nat
  host : Nat
  since : Nat
deriving Repr, DecidableEq

structure Pool where
  max : Nat
  waiting : List Ticket
  /-- The address and the time of each connection that closed without a key. -/
  silent : List (Nat × Nat)

def keepPlace : Nat := 4000
def silentFor : Nat := 30000
def silentShare : Nat := 4
def maxSilent : Nat := 4096

def forgetSilent (now : Nat) : List (Nat × Nat) → List (Nat × Nat)
  | [] => []
  | s :: rest =>
    if maxSilent < rest.length + 1 ∨ silentFor ≤ now - s.2 then forgetSilent now rest else s :: rest

def netN (w : List Ticket) (n : Nat) : Nat := w.countP (·.net == n)
def hostN (w : List Ticket) (h : Nat) : Nat := w.countP (·.host == h)
def silentN (p : Pool) (h : Nat) : Nat := p.silent.countP (·.1 == h)

/-- What a connection's network holds, and a quarter of its address's silence. -/
def share (p : Pool) (o : Ticket) : Nat := netN p.waiting o.net + silentN p o.host / silentShare
def weight (p : Pool) (h : Nat) : Nat := hostN p.waiting h + silentN p h / silentShare

/-- The connection had its time to prove a key. -/
def old (now : Nat) (o : Ticket) : Bool := keepPlace ≤ now - o.since

def top (f : Ticket → Nat) : List Ticket → Nat
  | [] => 0
  | o :: rest => Nat.max (f o) (top f rest)

inductive Choice where
  | room
  | evict (v : Ticket)
  | refuse
deriving Repr, DecidableEq

def anyOld (p : Pool) (now : Nat) : Choice :=
  match p.waiting.find? (old now) with
  | some v => .evict v
  | none => .refuse

/-- The newcomer's network holds less than the most crowded one, also with it. -/
def free (p : Pool) (t : Ticket) : Bool := netN p.waiting t.net + 1 < top (share p) p.waiting
def near (p : Pool) (t : Ticket) : Bool := !free p t && 0 < netN p.waiting t.net

/-- Who may pay: the newcomer's own network, or the most crowded ones. -/
def crowded (p : Pool) (t : Ticket) : List Ticket :=
  if near p t then p.waiting.filter (·.net == t.net)
  else p.waiting.filter (fun o => share p o == top (share p) p.waiting)

def largest (p : Pool) (t : Ticket) : Nat := top (fun o => weight p o.host) (crowded p t)
def payers (p : Pool) (t : Ticket) : List Ticket :=
  (crowded p t).filter (fun o => weight p o.host == largest p t)

def mayPush (p : Pool) (t : Ticket) : Bool :=
  free p t || (near p t && weight p t.host + 1 < largest p t)

/-- `takePlace`, with the test of `give` that calls it. -/
def choose (p : Pool) (t : Ticket) (perHost now : Nat) : Choice :=
  if perHost ≤ hostN p.waiting t.host then
    match (p.waiting.filter (·.host == t.host)).head? with
    | some v => if old now v then .evict v else .refuse
    | none => .refuse
  else if p.waiting.length < p.max then .room
  else
    match (payers p t).head?, (payers p t).getLast? with
    | some f, some l =>
      if old now f then .evict f
      else if mayPush p t then .evict l
      else anyOld p now
    | _, _ => anyOld p now

def insert (t : Ticket) : List Ticket → List Ticket
  | [] => [t]
  | o :: rest => if t.since < o.since then t :: o :: rest else o :: insert t rest

def place (p : Pool) (t : Ticket) : Choice → Pool
  | .room => { p with waiting := insert t p.waiting }
  | .evict v => { p with waiting := insert t (p.waiting.erase v) }
  | .refuse => p

def give (p : Pool) (t : Ticket) (perHost now : Nat) : Choice × Pool :=
  let p := { p with silent := forgetSilent now p.silent }
  let c := choose p t perHost now
  (c, place p t c)

/-- A connection closed. One that never proved a key counts as silence. -/
def leave (p : Pool) (id now : Nat) (silent : Bool) : Pool :=
  match p.waiting.find? (·.id == id) with
  | none => p
  | some t =>
    { p with
      waiting := p.waiting.erase t
      silent := if silent then p.silent ++ [(t.host, now)] else p.silent }

end GateSpec

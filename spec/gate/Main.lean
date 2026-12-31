import GateSpec

open GateSpec

def nats (line : String) : Option (List Nat) := (line.splitOn " ").mapM (·.toNat?)

def ids (p : Pool) : String := " ".intercalate (p.waiting.map (toString ·.id))

/-- Reads one step per line and answers with the choice and the ids that wait.
`0 max` starts a pool, `1 id net host since perHost now` is `give`,
`2 id now silent` is `leave`, and `3` flushes the answers. -/
partial def loop (inp out : IO.FS.Stream) (p : Pool) : IO Unit := do
  let line ← inp.getLine
  if line.isEmpty then return
  match nats line.trimAsciiEnd.toString with
  | some [0, room] =>
    out.putStrLn "new"
    loop inp out ⟨room, [], []⟩
  | some [1, id, net, host, since, perHost, now] =>
    let (c, p) := give p ⟨id, net, host, since⟩ perHost now
    let said := match c with
      | .room => "room"
      | .evict v => s!"evict {v.id}"
      | .refuse => "refuse"
    out.putStrLn s!"{said} | {ids p}"
    loop inp out p
  | some [2, id, now, silent] =>
    let p := leave p id now (silent == 1)
    out.putStrLn s!"left | {ids p}"
    loop inp out p
  | some [3] =>
    out.flush
    loop inp out p
  | _ =>
    out.putStrLn s!"cannot read {line}"
    loop inp out p

def main : IO Unit := do
  loop (← IO.getStdin) (← IO.getStdout) ⟨0, [], []⟩

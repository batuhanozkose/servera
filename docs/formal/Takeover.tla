------------------------------ MODULE Takeover ------------------------------
(***************************************************************************)
(* Automatic takeover of a Postgres database by its standby (ADR 0033).    *)
(*                                                                         *)
(* Two data nodes: the database (primary) and its standby. A register      *)
(* kept by a majority of the installation's nodes (modelled here as one    *)
(* atomic register: Register.tla checks the protocol that keeps it) says   *)
(* which node is the primary and whether it may commit without its         *)
(* standby:                                                                *)
(*                                                                         *)
(*   mode = "sync"   commits wait for the standby; the standby may be      *)
(*                   promoted.                                             *)
(*   mode = "alone"  the primary may commit without the standby; the       *)
(*                   standby may not be promoted.                          *)
(*                                                                         *)
(* The property: a write acknowledged to a client is never lost by a       *)
(* takeover. Nothing here depends on clocks or on how long anything        *)
(* takes: a node may be paused, cut off or slow for any time, the network  *)
(* may drop at any moment, and a node told it is no longer the primary     *)
(* may never hear it. Timing only decides when a takeover happens.         *)
(*                                                                         *)
(* Two flags turn on flawed variants, to show the property is not true by  *)
(* accident:                                                               *)
(*   AsyncNeedsRegister = FALSE: the primary stops waiting for its standby  *)
(*     on its own, as the sync guard does with two nodes (ADR 0032).       *)
(*   CatchUpBeforeSync = FALSE: the primary records "sync" as soon as it    *)
(*     waits for the standby again, before the standby has every write it  *)
(*     acknowledged alone.                                                 *)
(***************************************************************************)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    Nodes,               \* the database's two data nodes
    Writes,              \* the writes clients send (each once)
    MaxTakeovers,        \* how many takeovers to explore
    AsyncNeedsRegister,  \* see above
    CatchUpBeforeSync    \* see above

ASSUME Cardinality(Nodes) = 2

VARIABLES
    reg,        \* the register: [epoch, primary, mode]
    role,       \* role[n]: "primary", "standby" or "stopped"
    upstream,   \* upstream[n]: the node a standby copies from
    syncConf,   \* syncConf[n]: commits on n wait for a standby (synchronous_standby_names)
    wal,        \* wal[n]: the writes on n's disk, in order
    pending,    \* writes a primary has on its disk and has not acknowledged: <<node, write>>
    acked,      \* writes acknowledged to a client
    used,       \* writes sent so far
    linkUp,     \* the network between the two nodes works
    agent,      \* agent[n]: what n's agent is in the middle of
    mark,       \* mark[n]: n's WAL length when it waited for its standby again
    cp,         \* the control plane's takeover in progress: "idle" or the node it promotes
    takeovers   \* takeovers so far

vars == <<reg, role, upstream, syncConf, wal, pending, acked, used, linkUp, agent, mark, cp, takeovers>>

Other(n) == CHOOSE m \in Nodes : m # n
Has(n, w) == \E i \in 1..Len(wal[n]) : wal[n][i] = w
IsPrefix(s, t) == Len(s) <= Len(t) /\ SubSeq(t, 1, Len(s)) = s

TypeOK ==
    /\ reg.primary \in Nodes /\ reg.mode \in {"sync", "alone"} /\ reg.epoch \in Nat
    /\ role \in [Nodes -> {"primary", "standby", "stopped"}]
    /\ upstream \in [Nodes -> Nodes]
    /\ syncConf \in [Nodes -> BOOLEAN]
    /\ pending \subseteq Nodes \X Writes
    /\ acked \subseteq Writes /\ used \subseteq Writes
    /\ agent \in [Nodes -> {"idle", "goAsync", "recordSync"}]
    /\ cp \in Nodes \cup {"idle"}

Init ==
    /\ \E p \in Nodes :
        /\ reg = [epoch |-> 1, primary |-> p, mode |-> "sync"]
        /\ role = [n \in Nodes |-> IF n = p THEN "primary" ELSE "standby"]
        /\ upstream = [n \in Nodes |-> p]
        /\ syncConf = [n \in Nodes |-> n = p]
    /\ wal = [n \in Nodes |-> <<>>]
    /\ pending = {}
    /\ acked = {}
    /\ used = {}
    /\ linkUp = TRUE
    /\ agent = [n \in Nodes |-> "idle"]
    /\ mark = [n \in Nodes |-> 0]
    /\ cp = "idle"
    /\ takeovers = 0

-----------------------------------------------------------------------------
(* Clients and replication                                                 *)

\* A client commits on a primary: the commit is on its disk, not yet acknowledged.
Write(n, w) ==
    /\ role[n] = "primary"
    /\ w \notin used
    /\ wal' = [wal EXCEPT ![n] = Append(@, w)]
    /\ used' = used \cup {w}
    /\ pending' = pending \cup {<<n, w>>}
    /\ UNCHANGED <<reg, role, upstream, syncConf, acked, linkUp, agent, mark, cp, takeovers>>

\* The primary acknowledges the commit: at once when it does not wait for a standby, else once
\* the other node has the write on its disk (synchronous_commit = on).
Ack(n, w) ==
    /\ <<n, w>> \in pending
    /\ role[n] = "primary"
    /\ ~syncConf[n] \/ Has(Other(n), w)
    /\ acked' = acked \cup {w}
    /\ pending' = pending \ {<<n, w>>}
    /\ UNCHANGED <<reg, role, upstream, syncConf, wal, used, linkUp, agent, mark, cp, takeovers>>

\* The standby copies the next write of the primary it follows, over the network.
Replicate(s) ==
    /\ role[s] = "standby"
    /\ linkUp
    /\ LET u == upstream[s] IN
        /\ u # s
        /\ role[u] = "primary"
        /\ IsPrefix(wal[s], wal[u])
        /\ Len(wal[s]) < Len(wal[u])
        /\ wal' = [wal EXCEPT ![s] = Append(@, wal[u][Len(wal[s]) + 1])]
    /\ UNCHANGED <<reg, role, upstream, syncConf, pending, acked, used, linkUp, agent, mark, cp, takeovers>>

LinkDown == linkUp /\ linkUp' = FALSE /\ UNCHANGED <<reg, role, upstream, syncConf, wal, pending, acked, used, agent, mark, cp, takeovers>>
LinkUp == ~linkUp /\ linkUp' = TRUE /\ UNCHANGED <<reg, role, upstream, syncConf, wal, pending, acked, used, agent, mark, cp, takeovers>>

-----------------------------------------------------------------------------
(* The primary's agent: committing alone, and waiting for the standby again *)

\* The standby does not keep up (or the agent thinks so; any time is allowed here): the agent
\* asks the majority to let the primary commit alone, and stops waiting only once it may.
AskAlone(n) ==
    /\ role[n] = "primary" /\ syncConf[n] /\ agent[n] = "idle"
    /\ IF AsyncNeedsRegister
         THEN /\ reg.primary = n /\ reg.mode = "sync"
              /\ reg' = [reg EXCEPT !.mode = "alone"]
              /\ agent' = [agent EXCEPT ![n] = "goAsync"]
              /\ UNCHANGED syncConf
         ELSE /\ syncConf' = [syncConf EXCEPT ![n] = FALSE]
              /\ UNCHANGED <<reg, agent>>
    /\ UNCHANGED <<role, upstream, wal, pending, acked, used, linkUp, mark, cp, takeovers>>

GoAsync(n) ==
    /\ agent[n] = "goAsync"
    /\ syncConf' = [syncConf EXCEPT ![n] = FALSE]
    /\ agent' = [agent EXCEPT ![n] = "idle"]
    /\ UNCHANGED <<reg, role, upstream, wal, pending, acked, used, linkUp, mark, cp, takeovers>>

\* The standby follows again: commits wait for it first, then the register is told.
SyncAgain(n) ==
    /\ role[n] = "primary" /\ ~syncConf[n] /\ agent[n] = "idle"
    /\ role[Other(n)] = "standby" /\ upstream[Other(n)] = n
    /\ syncConf' = [syncConf EXCEPT ![n] = TRUE]
    /\ mark' = [mark EXCEPT ![n] = Len(wal[n])]
    /\ agent' = [agent EXCEPT ![n] = IF AsyncNeedsRegister THEN "recordSync" ELSE "idle"]
    /\ UNCHANGED <<reg, role, upstream, wal, pending, acked, used, linkUp, cp, takeovers>>

\* Only once the standby has everything the primary wrote while alone (its flush position is at
\* least the primary's WAL position when it started waiting again) is the register told "sync".
RecordSync(n) ==
    /\ agent[n] = "recordSync"
    /\ CatchUpBeforeSync => (upstream[Other(n)] = n /\ Len(wal[Other(n)]) >= mark[n] /\ IsPrefix(wal[Other(n)], wal[n]))
    /\ reg' = IF reg.primary = n /\ reg.mode = "alone" THEN [reg EXCEPT !.mode = "sync"] ELSE reg
    /\ agent' = [agent EXCEPT ![n] = "idle"]
    /\ UNCHANGED <<role, upstream, syncConf, wal, pending, acked, used, linkUp, mark, cp, takeovers>>

\* The agent restarts (or its process is killed) in the middle of anything: it forgets what it
\* was doing. Postgres keeps its settings.
AgentRestart(n) ==
    /\ agent[n] # "idle"
    /\ agent' = [agent EXCEPT ![n] = "idle"]
    /\ UNCHANGED <<reg, role, upstream, syncConf, wal, pending, acked, used, linkUp, mark, cp, takeovers>>

\* After a restart the agent reads the register again (through the majority) and goes on from
\* what it finds: allowed to commit alone, it may stop waiting; waiting already, it records
\* "sync" once the standby has everything written so far.
Reconcile(n) ==
    /\ role[n] = "primary" /\ agent[n] = "idle"
    /\ reg.primary = n /\ reg.mode = "alone" /\ syncConf[n]
    /\ \/ /\ syncConf' = [syncConf EXCEPT ![n] = FALSE]
          /\ UNCHANGED <<agent, mark>>
       \/ /\ agent' = [agent EXCEPT ![n] = "recordSync"]
          /\ mark' = [mark EXCEPT ![n] = Len(wal[n])]
          /\ UNCHANGED syncConf
    /\ UNCHANGED <<reg, role, upstream, wal, pending, acked, used, linkUp, cp, takeovers>>

-----------------------------------------------------------------------------
(* The takeover                                                            *)

\* The control plane takes over (when the primary's lease has run out; timing is not modelled:
\* it may happen at any moment): the majority records the standby as the primary, which only
\* succeeds while the primary may not commit alone, then the standby is promoted.
Decide(s) ==
    /\ cp = "idle" /\ takeovers < MaxTakeovers
    /\ role[s] = "standby"
    /\ reg.primary = upstream[s] /\ reg.primary # s
    /\ reg.mode = "sync"
    /\ reg' = [epoch |-> reg.epoch + 1, primary |-> s, mode |-> "alone"]
    /\ cp' = s
    /\ takeovers' = takeovers + 1
    /\ UNCHANGED <<role, upstream, syncConf, wal, pending, acked, used, linkUp, agent, mark>>

Promote(s) ==
    /\ cp = s
    /\ role' = [role EXCEPT ![s] = "primary"]
    /\ upstream' = [upstream EXCEPT ![s] = s]
    /\ syncConf' = [syncConf EXCEPT ![s] = FALSE]
    /\ cp' = "idle"
    /\ UNCHANGED <<reg, wal, pending, acked, used, linkUp, agent, mark, takeovers>>

\* A primary that learns it no longer is one stops (it may never learn).
Fence(n) ==
    /\ role[n] = "primary" /\ reg.primary # n
    /\ role' = [role EXCEPT ![n] = "stopped"]
    /\ pending' = {x \in pending : x[1] # n}
    /\ agent' = [agent EXCEPT ![n] = "idle"]
    /\ UNCHANGED <<reg, upstream, syncConf, wal, acked, used, linkUp, mark, cp, takeovers>>

\* A stopped node becomes the standby again, with a fresh copy of the primary (Add Standby).
Rebuild(n) ==
    /\ role[n] = "stopped" /\ linkUp /\ cp = "idle"
    /\ LET p == reg.primary IN
        /\ p # n /\ role[p] = "primary"
        /\ role' = [role EXCEPT ![n] = "standby"]
        /\ upstream' = [upstream EXCEPT ![n] = p]
        /\ wal' = [wal EXCEPT ![n] = wal[p]]
        /\ syncConf' = [syncConf EXCEPT ![n] = FALSE]
    /\ UNCHANGED <<reg, pending, acked, used, linkUp, agent, mark, cp, takeovers>>

-----------------------------------------------------------------------------

Next ==
    \/ \E n \in Nodes, w \in Writes : Write(n, w) \/ Ack(n, w)
    \/ \E n \in Nodes :
        \/ Replicate(n) \/ AskAlone(n) \/ GoAsync(n) \/ SyncAgain(n) \/ RecordSync(n)
        \/ AgentRestart(n) \/ Reconcile(n)
        \/ Decide(n) \/ Promote(n) \/ Fence(n) \/ Rebuild(n)
    \/ LinkDown \/ LinkUp

Spec == Init /\ [][Next]_vars

\* The property: every acknowledged write is on the node the register names as the primary,
\* so a takeover never loses one.
NoLostAck == \A w \in acked : Has(reg.primary, w)

=============================================================================

------------------------------ MODULE Register ------------------------------
(***************************************************************************)
(* The register of ADR 0033, kept by a majority of the nodes' agents with  *)
(* CASPaxos (Rystsov, "CASPaxos: Replicated State Machines without logs",  *)
(* 2018): every change is a compare-and-set that reads the latest value    *)
(* from a majority and writes the changed value to a majority, with no     *)
(* leader and no log.                                                      *)
(*                                                                         *)
(* A value is the history of the changes applied to it. A proposer may     *)
(* stop at any point (crash, timeout), a message may be delivered late,    *)
(* twice or never. The property: the values a majority has accepted are    *)
(* totally ordered (each one extends the ones before), so every change     *)
(* applies to the latest committed value, and a read through the majority  *)
(* never sees an older one: the register is linearizable. Takeover.tla     *)
(* relies on exactly that.                                                 *)
(***************************************************************************)
EXTENDS Naturals, Sequences, FiniteSets, TLC

CONSTANTS
    Acceptors,   \* the voting nodes' agents
    Proposers,   \* 1..k: the agents and the control plane that change the register
    MaxBallot,   \* ballots explored
    TakeHighest  \* FALSE: a flawed proposer that takes any promised value, not the newest

Majorities == {Q \in SUBSET Acceptors : 2 * Cardinality(Q) > Cardinality(Acceptors)}


IsPrefix(s, t) == Len(s) <= Len(t) /\ SubSeq(t, 1, Len(s)) = s

VARIABLES
    promised,   \* promised[a]: the highest ballot acceptor a promised
    accepted,   \* accepted[a]: [bal, val] it accepted last
    msgs,       \* every message sent
    pstate,     \* pstate[p]: "idle", "preparing" or "accepting"
    pbal,       \* pbal[p]: the proposer's current ballot
    pchange,    \* pchange[p]: the change it applies: its own number, or 0 for a read
    pval        \* pval[p]: the value it sends for acceptance

vars == <<promised, accepted, msgs, pstate, pbal, pchange, pval>>

\* Each proposer owns the ballots congruent to it modulo the number of proposers, and uses them in
\* order (skipping some would change nothing: Paxos only needs them unique and increasing).
NextBallot(p) == IF pbal[p] = 0 THEN p ELSE pbal[p] + Cardinality(Proposers)

Init ==
    /\ promised = [a \in Acceptors |-> 0]
    /\ accepted = [a \in Acceptors |-> [bal |-> 0, val |-> <<>>]]
    /\ msgs = {}
    /\ pstate = [p \in Proposers |-> "idle"]
    /\ pbal = [p \in Proposers |-> 0]
    /\ pchange = [p \in Proposers |-> 0]
    /\ pval = [p \in Proposers |-> <<>>]

\* A proposer starts a change (its own number appended) or a read, with its next ballot.
Prepare(p, c) ==
    /\ pstate[p] = "idle"
    /\ NextBallot(p) <= MaxBallot
    /\ msgs' = msgs \cup {[type |-> "prepare", bal |-> NextBallot(p)]}
    /\ pstate' = [pstate EXCEPT ![p] = "preparing"]
    /\ pbal' = [pbal EXCEPT ![p] = NextBallot(p)]
    /\ pchange' = [pchange EXCEPT ![p] = c]
    /\ UNCHANGED <<promised, accepted, pval>>

\* An acceptor promises a higher ballot and says what it accepted last.
Promise(a) ==
    \E m \in msgs :
        /\ m.type = "prepare" /\ m.bal > promised[a]
        /\ promised' = [promised EXCEPT ![a] = m.bal]
        /\ msgs' = msgs \cup {[type |-> "promise", bal |-> m.bal, acc |-> a, abal |-> accepted[a].bal, aval |-> accepted[a].val]}
        /\ UNCHANGED <<accepted, pstate, pbal, pchange, pval>>

\* With promises from a majority, the proposer takes the value accepted at the highest ballot
\* among them, applies its change, and asks for it to be accepted.
Propose(p) ==
    /\ pstate[p] = "preparing"
    /\ \E Q \in Majorities :
        LET ps == {m \in msgs : m.type = "promise" /\ m.bal = pbal[p] /\ m.acc \in Q}
            newest == {m \in ps : \A n \in ps : n.abal <= m.abal}
        IN /\ \A a \in Q : \E m \in ps : m.acc = a
           /\ \E top \in IF TakeHighest THEN newest ELSE ps :
              LET new == IF pchange[p] = 0 THEN top.aval ELSE Append(top.aval, pchange[p]) IN
              /\ msgs' = msgs \cup {[type |-> "accept", bal |-> pbal[p], val |-> new]}
              /\ pstate' = [pstate EXCEPT ![p] = "accepting"]
              /\ pval' = [pval EXCEPT ![p] = new]
    /\ UNCHANGED <<promised, accepted, pbal, pchange>>

\* An acceptor accepts a value at a ballot it has not promised to go past.
Accept(a) ==
    \E m \in msgs :
        /\ m.type = "accept" /\ m.bal >= promised[a]
        /\ promised' = [promised EXCEPT ![a] = m.bal]
        /\ accepted' = [accepted EXCEPT ![a] = [bal |-> m.bal, val |-> m.val]]
        /\ msgs' = msgs \cup {[type |-> "accepted", bal |-> m.bal, acc |-> a, val |-> m.val]}
        /\ UNCHANGED <<pstate, pbal, pchange, pval>>

\* The proposer is done: committed once a majority accepted, or given up at any moment.
Finish(p) ==
    /\ pstate[p] # "idle"
    /\ pstate' = [pstate EXCEPT ![p] = "idle"]
    /\ UNCHANGED <<promised, accepted, msgs, pbal, pchange, pval>>

Next ==
    \/ \E p \in Proposers, c \in {0, 1} : Prepare(p, IF c = 0 THEN 0 ELSE p)
    \/ \E p \in Proposers : Propose(p) \/ Finish(p)
    \/ \E a \in Acceptors : Promise(a) \/ Accept(a)

Spec == Init /\ [][Next]_vars

\* A value is chosen once a majority accepted it at one ballot.
Chosen == {v \in {m.val : m \in {x \in msgs : x.type = "accepted"}} :
             \E b \in 1..MaxBallot, Q \in Majorities :
               \A a \in Q : [type |-> "accepted", bal |-> b, acc |-> a, val |-> v] \in msgs}

\* The voters are interchangeable: TLC checks one ordering of them for all.
Symmetry == Permutations(Acceptors)

\* The property: chosen values are totally ordered, each extending the ones before.
Linearizable == \A v, w \in Chosen : IsPrefix(v, w) \/ IsPrefix(w, v)

=============================================================================

# 0001. Hosting provider for the first production node

- **Status:** Proposed
- **Date:** 2026-12-07

## Context

Our workload on a usage-based platform (Railway) is mostly memory held by idle containers and
egress, while CPU is nearly idle, and its cost grows with every project.

Servera needs a first production node that holds all current projects with headroom, has
unmetered traffic, protects database data against a disk failure, and keeps a flat monthly cost.

## Decision

Rent a **Hetzner AX42** dedicated server (Ryzen 7 PRO 8700GE, 64 GB DDR5 ECC,
2x 512 GB NVMe, unlimited traffic) in **Falkenstein or Nuremberg**, for €99/month + €49 setup,
plus a **Hetzner Storage Box BX11** (1 TB, ~€3.20/month) for off-site backups.

## Alternatives considered

- **Hetzner Server Auction (64 GB, €40-52).** Cheapest, no setup fee, but used hardware with
  SATA SSDs and mostly non-ECC RAM. Kept as the option for a second node.
- **Hetzner AX102 (128 GB, €259).** More than we need today.
- **Hetzner Cloud CCX33/CPX62 (32 GB, €111-139).** Half the RAM for more money after the 2026
  repricing, and out of stock in the EU at the time of writing.
- **netcup RS 8000 (64 GB, €148 incl. VAT, 12-month term).** More cores, higher price, long term.
- **Staying on Railway.** Cost grows with every project; egress pricing penalizes relay workloads.


## Timing

Development is local-first (see [ROADMAP](../ROADMAP.md)). The server is ordered at **M12**,
when we are ready to migrate real projects. Before ordering, prices and sizing are re-checked
against the measured footprint of Servera itself, and this ADR is updated or superseded.

## Consequences

- Monthly cost becomes flat (~€102) and independent of the number of projects until ~50 GB RAM.
- A single server is a single point of failure. We mitigate with RAID 1, off-site backups,
  a tested restore procedure, and a multi-node-ready Servera design.
- We take over operations Railway did for us (TLS, builds, backups, patching, monitoring).
  Building those is the point of Servera.
- Hetzner's 2026 price changes show prices can move; we stay on monthly terms (no long contract).

# 0001. Hosting provider for the first production node

- **Status:** Accepted
- **Date:** 2026-12-07, revised 2026-12-08 at ordering

## Context

Our workload on a usage-based platform (Railway) is mostly memory held by idle containers and
egress, while CPU is nearly idle, and its cost grows with every project.

Servera needs a first production node that holds all current projects with headroom, has
unmetered traffic, protects database data against a disk failure, and keeps a flat monthly cost.
Measured at ordering: about 12 GB of application memory on Railway (including a project we will
keep but no longer develop), Servera's own services about 200 MB, plus 2-4 GB for builds. The
need today is 16-24 GB.

## Decision

Rent a **Hetzner AX42-1** dedicated server (Ryzen 7 PRO 8700GE, 8 cores, 64 GB DDR5 without ECC,
2x 512 GB NVMe, unlimited traffic, 1 Gbit/s) in **Falkenstein (FSN1)** with Ubuntu 26.04 LTS and
SSH-key login only: €97.30/month + €1.70 for the IPv4 address (€99 in all) and €49 once, excluding
VAT. Billing is hourly with a monthly cap and no minimum term.

Off-site backups go to a **Hetzner Storage Box BX11** (1 TB, €3.20/month) in **Helsinki (HEL1)**, a
different data center from the server.

### ECC

The first version of this ADR assumed ECC memory at €99. At ordering, the €99 type (AX42-1) has no
ECC; the ECC type (AX42-2) is €187.30/month. We chose AX42-1: silent memory corruption is rare, and
what it could damage is covered by other layers. PostgreSQL 18 enables data checksums by default
(checked on Servera's own database and on imported app databases: `data_checksums = on`), the
disks are mirrored (RAID 1), and backups are off-site with a tested restore. A later node, or a
replacement, can be ECC if the budget allows.

## Alternatives considered

Prices on 2026-12-08, monthly, excluding VAT.

- **Hetzner AX42-2 (ECC, €187.30 + €49 setup).** Nearly twice the price for ECC alone.
- **Hetzner Cloud CPX52 (24 GB, 12 shared vCPU, €84.99, no setup fee).** Resizable from the panel
  and no setup fee, but 24 GB for about the price of 64 GB here; every resize raises the bill,
  which is what we are leaving Railway over. The best choice for someone who wants no one-off cost.
- **Hetzner Cloud CPX42 (16 GB, €58.99).** Too tight with every project moved.
- **Hetzner Server Auction (used, no setup fee).** Prices rose with memory prices: €86.70 and up
  for 64 GB on 2015-era Intel CPUs (€88.70 with ECC). Kept for a second node when prices fall.
- **Hetzner AX102 (128 GB, €259).** More than we need.
- **Contabo Cloud VPS 16 (64 GB, €40 incl. VAT, no setup fee).** Cheapest per GB, but Contabo
  positions this line for lighter workloads and points databases to its pricier Performance line;
  not where several production databases should live.
- **netcup RS 8000 (64 GB, €148 incl. VAT, 12-month term).** More expensive, long term.
- **Staying on Railway.** Cost grows with every project; egress pricing penalizes relay workloads.

## Growing

Servera is multi-node ([ADR 0011](0011-multi-node.md)): when this server is not enough, another
server of any size joins from the dashboard and services move to it (databases with a short
copy). A dedicated server's memory cannot be raised in place; moving to a bigger one is join,
drain, move the databases, remove. Hourly billing limits the overlap to the days both run.

## Consequences

- Monthly cost becomes flat (about €102 with the Storage Box, excluding VAT) and independent of
  the number of projects until about 50 GB of memory.
- A single server is a single point of failure. We mitigate with RAID 1, off-site backups, a
  tested restore procedure, and a multi-node design.
- We take over operations Railway did for us (TLS, builds, backups, patching, monitoring).
  Building those is the point of Servera.
- Hetzner's 2026 price changes show prices can move; we stay on monthly terms.

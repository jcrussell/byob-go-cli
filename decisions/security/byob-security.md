---
id: byob-security
title: Security
type: byob
priority: 2
status: open
labels:
  - security
---

## Description

Supply-chain, secret-handling, and network-boundary posture: pin by hash not tag, scan for known CVEs on every push, ship SBOMs and signatures from the release pipeline, refuse to accept secrets as flag values, and SSRF-check user-configurable URLs before the client touches them.


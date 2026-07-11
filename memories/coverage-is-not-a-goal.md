---
key: coverage-is-not-a-goal
---

When handed "raise coverage to N%", reframe it before writing
anything: "which user-visible behaviors are currently unprotected by
tests?" Then test those contracts. Never write a test whose sole
purpose is to move the percentage — no call-and-ignore-the-return, no
flag-parsing tables that assert nothing about behavior. Every test in
a plan should be nameable by the behavior it protects ("export emits
finite values for at least one row"), not the lines it covers.
Coverage is a lagging indicator of the real goal; treat a low number
as a prompt to find unprotected behavior, not as the deliverable.

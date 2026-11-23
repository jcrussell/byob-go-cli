---
key: coverage-is-not-a-goal
---

When handed "raise coverage to N%", reframe it first: which
user-visible behaviors have no test? Test those. Never write a test
only to move the percentage (call-and-ignore-the-return, flag-parsing
tables that assert no behavior). Name every planned test by the
behavior it protects ("export emits finite values for at least one
row"), not the lines it covers. Coverage lags the real goal; a low
number is a prompt to find unprotected behavior, not the deliverable.

---
id: byob-security.6
title: SSRF guard on user-configurable URLs, re-checked on every redirect hop
type: byob
priority: 2
status: open
parent: byob-security
labels:
  - http
  - security
revisions:
  - version: v0.5.0
    kind: correction
    summary: The validator wrapped url.Parse's error, which quotes the whole raw URL, userinfo and query included - return a fixed message
    check: in the SSRF URL validator, look for url.Parse's error wrapped with %w or printed with %v
---

## Description

Problem: once a config file or flag can set an endpoint URL (and
byob-config.1 loads project configs from any directory), a hostile
or shared config can aim the CLI's client at whatever the user can
reach: `localhost` admin ports, cloud metadata at
`169.254.169.254`, RFC 1918 services behind the firewall. In CI
with cloud credentials, that's credential theft.

Idea: validate every operator-controlled URL after config load,
before the client touches it (byob-input-validation.5), and again
on every redirect hop.

- **Scheme**: `http` or `https` only.
- **Address**: check an IP literal directly; otherwise resolve the
  host and check **every** returned address. Reject loopback,
  link-local (which covers the metadata endpoint), private,
  unspecified and multicast; `net/netip` has a predicate for each.
  Those don't exhaust special-purpose space: add CGNAT
  (`100.64.0.0/10`) and benchmarking (`198.18.0.0/15`) if your
  threat model includes them.
- **Redirects**: a 302 to `127.0.0.1` defeats the initial check.
  Set `client.CheckRedirect` to re-run the validation on each hop's
  `req.URL`. A custom hook replaces the stdlib default, so restore
  the 10-hop cap.
- **Escape hatch**: self-hosted deployments need private endpoints.
  Make the opt-out a per-source config field (`allow_private =
  true`), carried to the redirect hook as a request context key,
  which survives redirect hops, so it never becomes a process-wide
  switch. Name the knob in the rejection message.
- **Scope**: operator-controlled URLs only. Hardcoded endpoints
  skip the guard, but comment at the guard site that new
  configurable sources must route through it.

Tradeoffs: the check resolves DNS before the dial, so a
DNS-rebinding attacker can pass it and rebind before connect.
Closing that needs the check inside `Transport.DialContext`, which
applies the policy to every request, hardcoded endpoints included;
take that only if rebinding is in your threat model. ~60 lines for
the boundary and redirect version.

## Design

```go
func ValidatePublicHTTPURL(ctx context.Context, urlStr string) error {
    u, err := url.Parse(urlStr)
    // Not %w: url.Parse's error quotes the raw URL, which may carry
    // a credential (byob-input-validation.5).
    if err != nil { return errors.New("url does not parse") }
    if u.Scheme != "http" && u.Scheme != "https" {
        return fmt.Errorf("scheme %q is not http or https", u.Scheme)
    }
    host := u.Hostname()
    if host == "" { return errors.New("url has no host") }

    if addr, err := netip.ParseAddr(host); err == nil {
        return checkPublicAddr(addr, host) // IP literal
    }
    addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
    if err != nil { return fmt.Errorf("resolve %q: %w", host, err) }
    if len(addrs) == 0 { // a successful-but-empty answer must not pass:
        // the dial later re-resolves independently of this check
        return fmt.Errorf("resolve %q: no addresses returned", host)
    }
    for _, a := range addrs {
        if err := checkPublicAddr(a, host); err != nil { return err }
    }
    return nil
}

func checkPublicAddr(addr netip.Addr, host string) error {
    addr = addr.Unmap() // ::ffff:0.0.0.0 is not IsUnspecified until unmapped
    switch {
    case addr.IsLoopback(),
        addr.IsLinkLocalUnicast(), addr.IsLinkLocalMulticast(),
        addr.IsPrivate(), addr.IsUnspecified(), addr.IsMulticast():
        return fmt.Errorf(
            "refusing %q: resolves to non-public %s (set allow_private = true to override)",
            host, addr)
    }
    return nil
}
```

```go
// Factory's client wiring — redirect hops re-validated:
client := &http.Client{
    Transport: transport,
    CheckRedirect: func(req *http.Request, via []*http.Request) error {
        if len(via) >= 10 { // custom hook replaces the stdlib default; restore its cap
            return errors.New("stopped after 10 redirects")
        }
        if allowPrivateFromContext(req.Context()) {
            return nil // per-source opt-in, carried on the request context
        }
        if err := ValidatePublicHTTPURL(req.Context(), req.URL.String()); err != nil {
            return fmt.Errorf("redirect blocked: %w", err)
        }
        return nil
    },
}
```


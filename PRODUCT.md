# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Primary users are individuals who operate their own Cloudflare IP optimization and subscription setup. They may use the web console from a phone, tablet, or computer and want to finish configuration and routine operations without specialist setup knowledge.

## Product Purpose

EdgePick collects official and relay endpoint candidates, measures and filters them, and can publish the resulting endpoints as subscriptions. Success means a user can configure the required connection, run an optimization, understand its outcome, and manage a usable subscription with little friction.

## Positioning

The product combines endpoint sourcing, current-run measurement and filtering, subscription generation, and local cross-platform operation in one tool. It distinguishes newly measured results from historical candidates and can verify WebSocket handshakes before publication.

## Operating Context

The individual runs a local EdgePick service and opens its management console in a browser. Typical work includes setting connection credentials, choosing optimization settings, starting or reviewing a run, inspecting endpoint results, and generating or maintaining subscription links. The same workflows may be used from a phone while away from a desktop.

## Capabilities and Constraints

- The web console is implemented with Vue and is also embedded in desktop and Android packages.
- It manages official/relay optimization, IPv4/IPv6 and HTTP/HTTPS endpoints, download testing, schedules, results, subscriptions, health checks, backups, and updates.
- Optimization history can be isolated by a manually selected network profile. The application does not detect the operating system's current network or read SSIDs.
- Health checks report endpoint/Trace checks; they do not claim that WS or real proxy traffic was measured. Optional repair actions are guarded and do not claim recovery without a follow-up check.
- Preserve the existing API contracts, security checks, subscription credentials, data migration behavior, and cross-platform shell affordances.
- User-reported priority: make personal operation convenient and configuration simple.
- Undecided: no distinct customer segment beyond individual self-operation has been confirmed.

## Brand Commitments

- Preserve the product name EdgePick and its existing Chinese-language terminology and direct operational voice.
- No additional visual brand asset, logo specification, or binding color reference has been confirmed.

## Evidence on Hand

- Real product copy, configuration names, states, and workflow labels are present in `web/src/`.
- Functional test evidence is in `web/e2e/`.
- No approved promotional photography, testimonials, customer data, or externally sourced performance claims are available. Do not invent them.

## Product Principles

1. Keep connection and optimization setup understandable to an individual operator.
2. Make the current operation and its outcome easy to find.
3. Distinguish measured, historical, pending, and unverified states honestly.
4. Preserve user data, credentials, links, and the behavior of existing cross-platform workflows.

## Accessibility & Inclusion

- Support keyboard operation and visible focus states.
- Keep controls readable and usable with touch input on narrow phone screens as well as desktop pointer/keyboard use.
- Respect reduced-motion preferences and avoid relying on color alone to communicate task state.

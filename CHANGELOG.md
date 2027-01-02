# Changelog

## [v0.21.20](https://github.com/nakatanakatana/mytools/compare/v0.21.19...v0.21.20) - 2027-01-02

### Maintenance & Others
- fix(deps): update module github.com/moznion/go-sqletch to v0.0.15 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/648

## [v0.21.19](https://github.com/nakatanakatana/mytools/compare/v0.21.18...v0.21.19) - 2027-01-02

### Maintenance & Others
- fix(security): remediate Critical and High security audit findings by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/644
- fix(deps): update fiatjaf.com/nostr digest to 0d0f9fc by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/643
- fix(deps): update github.com/envoyproxy/go-control-plane/envoy digest to 83eddfa by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/642
- chore(deps): update dependency k1low/octocov to v0.83.6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/646
- chore(deps): update dependency lucide to v1.97.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/647

## [v0.21.18](https://github.com/nakatanakatana/mytools/compare/v0.21.17...v0.21.18) - 2027-01-01

### Maintenance & Others
- chore(deps): update dependency @tanstack/virtual-core to v3.22.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/637
- fix(deps): update module github.com/benbjohnson/litestream to v0.5.22 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/638
- fix(deps): update module github.com/creack/pty to v1.1.25 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/639
- fix(nostr-client): clamp media wrapper max-height for tall portrait images and videos by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/641

## [v0.21.17](https://github.com/nakatanakatana/mytools/compare/v0.21.16...v0.21.17) - 2026-12-31

### Maintenance & Others
- feat(sandbox-control): migrate Web UI to embedded SolidJS SPA by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/635

## [v0.21.16](https://github.com/nakatanakatana/mytools/compare/v0.21.15...v0.21.16) - 2026-12-31

### Maintenance & Others
- feat(sandbox-control,pi-durable-runner): add waiting_input status and fix dev-superpowers grant TTL by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/631
- fix(sandbox-control): truncate auto-generated run titles at rune boundaries by @nakatanakatana-agent[bot] in https://github.com/nakatanakatana/mytools/pull/629
- feat(nostr-client): keep relative timestamps and poll deadlines in sync with the current time by @nakatanakatana-agent[bot] in https://github.com/nakatanakatana/mytools/pull/632
- feat(sandbox-control): make Web UI tables, tabs, and forms responsive on mobile screens by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/634

## [v0.21.15](https://github.com/nakatanakatana/mytools/compare/v0.21.14...v0.21.15) - 2026-12-31

### Maintenance & Others
- feat(pi-durable-runner,sandbox-control): bundle obra/superpowers skills and add dev-superpowers durable preset by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/627

## [v0.21.14](https://github.com/nakatanakatana/mytools/compare/v0.21.13...v0.21.14) - 2026-12-31

### Maintenance & Others
- Update github.com/envoyproxy/go-control-plane/envoy digest to 3fed7c3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/624
- fix(nostr-client): key virtualized list items by item key to preserve state on resize by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/626

## [v0.21.13](https://github.com/nakatanakatana/mytools/compare/v0.21.12...v0.21.13) - 2026-12-30

### Maintenance & Others
- Update github.com/envoyproxy/go-control-plane/envoy digest to 371bba2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/621
- fix(sandbox-control): wrap htmx js hx-vals expression in object literal braces by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/623

## [v0.21.12](https://github.com/nakatanakatana/mytools/compare/v0.21.11...v0.21.12) - 2026-12-30

### Maintenance & Others
- perf(sandbox-control,pi-durable-runner): load run timeline asynchronously with tail=5 and on-demand older events by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/618
- fix(sandbox-control): resume terminal durable runs and re-apply initial grants on steer/follow-up by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/620

## [v0.21.11](https://github.com/nakatanakatana/mytools/compare/v0.21.10...v0.21.11) - 2026-12-30

### Maintenance & Others
- fix(credential-broker): strip owner prefix from GitHub installation token repositories and log API error message by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/616
- feat(sandbox-control): add Hide completed toggle to Durable Sessions & Automation Runs list by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/615

## [v0.21.10](https://github.com/nakatanakatana/mytools/compare/v0.21.9...v0.21.10) - 2026-12-30

### Maintenance & Others
- feat(sandbox-control): collapse older execution timeline events beyond latest 5 by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/611
- feat(pi-durable-runner,sandbox-control): add 30-day TTL pruning for SQLite sessions and runs by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/612
- fix(sandbox-control): resolve durable runs by ID on report/approval and format UI timestamps in local timezone by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/613

## [v0.21.9](https://github.com/nakatanakatana/mytools/compare/v0.21.8...v0.21.9) - 2026-12-30

### Maintenance & Others
- fix(sandbox-control): preserve text selection during timeline and device-flow polling by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/607
- feat(credential-broker,pi-durable-runner): inject LLM session headers at proxy and load shared models.json by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/610

## [v0.21.8](https://github.com/nakatanakatana/mytools/compare/v0.21.7...v0.21.8) - 2026-12-29

### Maintenance & Others
- fix(pi-durable-runner): set Bifrost compat flags and record reply/error details by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/605

## [v0.21.7](https://github.com/nakatanakatana/mytools/compare/v0.21.6...v0.21.7) - 2026-12-29

### Maintenance & Others
- feat(sandbox-control): reorganize UI into 4 tabs and add manual pi-durable chat by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/603

## [v0.21.6](https://github.com/nakatanakatana/mytools/compare/v0.21.5...v0.21.6) - 2026-12-29

### Maintenance & Others
- feat(sandbox-control): add CronJob event endpoint, trigger CLI, and manual UI run by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/601

## [v0.21.5](https://github.com/nakatanakatana/mytools/compare/v0.21.4...v0.21.5) - 2026-12-29

### Maintenance & Others
- Update dependency typescript to v7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/596
- Update dependency @types/node to v26 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/595
- refactor(sandbox-control): organize automation and web packages by responsibility by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/598

## [v0.21.4](https://github.com/nakatanakatana/mytools/compare/v0.21.3...v0.21.4) - 2026-12-29

### Maintenance & Others
- feat: add pi-durable-runner, steering UI, and lazy pi-ephemeral sandbox delegation by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/592

## [v0.21.3](https://github.com/nakatanakatana/mytools/compare/v0.21.2...v0.21.3) - 2026-12-29

### Maintenance & Others
- Update dependency @earendil-works/pi-coding-agent to v1.12.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/588
- fix(sandbox-control): permit initial_grants tools in approval requests by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/590
- feat(sandbox-control): suspend sandboxes while waiting for approval (72h default wait_ttl) by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/591
- Update github.com/envoyproxy/go-control-plane/envoy digest to 1ac2994 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/586
- Update k8s.io/utils digest to df350c7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/587

## [v0.21.2](https://github.com/nakatanakatana/mytools/compare/v0.21.1...v0.21.2) - 2026-12-28

### Maintenance & Others
- Update module github.com/moznion/go-sqletch to v0.0.14 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/584
- feat(sandbox-control): add sandbox_submit_report MCP tool for post-remediation reports by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/583

## [v0.21.1](https://github.com/nakatanakatana/mytools/compare/v0.21.0...v0.21.1) - 2026-12-28

### Maintenance & Others
- fix(sandbox-control): render approval request sections as plain text by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/580
- Update github.com/envoyproxy/go-control-plane/envoy digest to 4ef1e2a by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/581

## [v0.21.0](https://github.com/nakatanakatana/mytools/compare/v0.20.4...v0.21.0) - 2026-12-28

### Maintenance & Others
- Update module github.com/ncruces/go-sqlite3 to v0.39.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/575
- feat(nostr-client): add NIP-88 poll display, tallying, and voting support by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/577
- feat(nostr-client): support NIP-30/36/89/92/14/12 tags and hashtag timeline by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/578
- feat(nostr): emit and display NIP-48 proxy tags for bridged posts and profiles by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/579

## [v0.20.4](https://github.com/nakatanakatana/mytools/compare/v0.20.3...v0.20.4) - 2026-12-27

### Maintenance & Others
- Update dependency nostr-tools to v2.27.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/572
- feat(nostr-client): add follow status and follow/unfollow button on user profiles by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/574
- Update github.com/envoyproxy/go-control-plane/envoy digest to 3013390 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/571
- feat(sandbox-control): support escalated_permissions in approval policy by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/570

## [v0.20.3](https://github.com/nakatanakatana/mytools/compare/v0.20.2...v0.20.3) - 2026-12-27

### Maintenance & Others
- feat(sandbox): add Phase 2-3 Tier 1/2 k8s-ops-mcp tools, approval gate UI, and Mode B grant escalation by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/568

## [v0.20.2](https://github.com/nakatanakatana/mytools/compare/v0.20.1...v0.20.2) - 2026-12-27

### Maintenance & Others
- feat(sandbox): add Phase 1 event-driven automation, dynamic hooks, and k8s-ops-mcp by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/566

## [v0.20.1](https://github.com/nakatanakatana/mytools/compare/v0.20.0...v0.20.1) - 2026-12-27

### Maintenance & Others
- feat(nostr-client): add Japanese/English i18n support and language switcher by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/563
- Update module github.com/mmcdole/gofeed to v2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/476
- Update module github.com/mmcdole/gofeed/v2 to v2.0.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/565

## [v0.20.0](https://github.com/nakatanakatana/mytools/compare/v0.19.3...v0.20.0) - 2026-12-27

### Maintenance & Others
- feat(nostr-client): add raw event JSON modal in event detail view by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/555
- Update dependency vite to v8.4.6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/558
- Update module github.com/moznion/go-sqletch to v0.0.13 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/559
- fix(nostr-client): ignore npub embedded in HTTP URLs when extracting profile mentions by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/556
- Update github.com/envoyproxy/go-control-plane/envoy digest to 797fe30 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/554
- fix(nostr-client): reliably scroll to top when showing pending new notes by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/560
- fix(nostr-client): allow alt-modified ? and . symbol shortcuts on compact keyboards by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/561
- feat(nostr-client): display following/follower counts and add follow list pages by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/562

## [v0.19.3](https://github.com/nakatanakatana/mytools/compare/v0.19.2...v0.19.3) - 2026-12-26

### Maintenance & Others
- fix(nostr-client): keep relay subscriptions alive and show connected relay count by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/552
- Update github.com/envoyproxy/go-control-plane/envoy digest to 795a7e3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/551

## [v0.19.2](https://github.com/nakatanakatana/mytools/compare/v0.19.1...v0.19.2) - 2026-12-26

### Maintenance & Others
- Release for v0.19.1 by @nakatanakatana-release-bot[bot] in https://github.com/nakatanakatana/mytools/pull/548
- feat(nostr-client): align focused note to top on j/k navigation by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/549

## [v0.19.1](https://github.com/nakatanakatana/mytools/compare/v0.19.0...v0.19.1) - 2026-12-26

### Maintenance & Others
- feat(nostr-client): improve reply indicators, lightbox modal, and scroll restoration by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/545
- Update github.com/envoyproxy/go-control-plane/envoy digest to 3877081 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/541
- Update dependency lucide to v1.96.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/547
- Release for v0.19.1 by @nakatanakatana-release-bot[bot] in https://github.com/nakatanakatana/mytools/pull/546

## [v0.19.0](https://github.com/nakatanakatana/mytools/compare/v0.18.7...v0.19.0) - 2026-12-26

### Maintenance & Others
- Update dependency @earendil-works/pi-coding-agent to v1.9.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/511
- Update dependency aquaproj/aqua-registry to v4.604.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/512
- Update dependency @earendil-works/pi-coding-agent to v1.10.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/515
- Update dependency aquaproj/aqua-registry to v4.605.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/516
- Update module github.com/benbjohnson/litestream to v0.5.21 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/517
- Update module golang.org/x/crypto to v0.62.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/470
- Update dependency aquaproj/aqua-registry to v4.606.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/518
- Update dependency aquaproj/aqua to v2.66.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/521
- Update dependency aqua to v2.66.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/520
- Update module sigs.k8s.io/agent-sandbox to v1.0.15 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/522
- Update dependency aquaproj/aqua-registry to v4.607.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/524
- Update module github.com/coder/websocket to v1.8.17 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/525
- Update dependency aqua to v2.66.5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/529
- Update dependency aqua to v2.66.6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/530
- Update dependency aquaproj/aqua-registry to v4.608.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/531
- Update dependency aquaproj/aqua-registry to v4.609.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/532
- Update dependency aqua to v2.66.7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/533
- Update dependency goreleaser/goreleaser to v2.20.7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/534
- Update module github.com/sqldef/sqldef/v3 to v3.11.32 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/535
- Update dependency aquaproj/aqua-registry to v4.610.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/536
- ci: restore octocov-action for artifact report upload by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/538
- Update golang:1.27 Docker digest to 3e9fdd8 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/528
- Update Songmu/tagpr digest to 7318650 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/527
- Update Node.js to 91800df by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/523
- Update google.golang.org/genproto/googleapis/rpc digest to 6871568 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/514
- Update github.com/envoyproxy/go-control-plane/envoy digest to 3b7f6ad by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/510
- Update fiatjaf.com/nostr digest to 8f05cbe by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/509
- Update actions/create-github-app-token digest to acaece7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/526
- Update module github.com/sqldef/sqldef/v3 to v3.12.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/539
- Update dependency sqlc-dev/sqlc to v1.32.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/537
- Update dependency @earendil-works/pi-coding-agent to v1.11.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/540
- feat(nostr-client): add SolidJS mobile Nostr client embedded in Go binary by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/542
- Update dependency typescript to v7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/543
- Update dependency aquaproj/aqua-registry to v4.611.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/544

## [v0.18.7](https://github.com/nakatanakatana/mytools/compare/v0.18.6...v0.18.7) - 2026-12-13

### Maintenance & Others
- feat(agent-sandbox): filter mcp.json by active grants and auto-reload pi on sync by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/507

## [v0.18.6](https://github.com/nakatanakatana/mytools/compare/v0.18.5...v0.18.6) - 2026-12-13

### Maintenance & Others
- feat(agent-sandbox): add Slack OAuth Web UI login and fix empty allowed_tools JSON array by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/505

## [v0.18.5](https://github.com/nakatanakatana/mytools/compare/v0.18.4...v0.18.5) - 2026-12-13

### Maintenance & Others
- feat(agent-sandbox): add Pi AGENTS.md/skills profiles and Web Push notifications by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/503
- Update Node.js to v26 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/499
- Update dependency @xterm/xterm to v6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/498

## [v0.18.4](https://github.com/nakatanakatana/mytools/compare/v0.18.3...v0.18.4) - 2026-12-13

### Maintenance & Others
- Update dependency @xterm/addon-fit to v0.11.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/497
- fix(agent-sandbox): add fd, expand models.json env, add MCP Grants UI, and use path-based preview routing by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/501

## [v0.18.3](https://github.com/nakatanakatana/mytools/compare/v0.18.2...v0.18.3) - 2026-12-13

### Maintenance & Others
- ci: add scheduled GHCR untagged package cleanup script and workflow by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/494
- feat(agent-sandbox): add pi-sandbox, pty-supervisor, and Web-only sandbox-control with auto-suspend by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/493
- Update dependency @earendil-works/pi-coding-agent to v1.9.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/496
- Release for v0.18.3 by @nakatanakatana-release-bot[bot] in https://github.com/nakatanakatana/mytools/pull/495

## [v0.18.3](https://github.com/nakatanakatana/mytools/compare/v0.18.2...v0.18.3) - 2026-12-13

### Maintenance & Others
- ci: add scheduled GHCR untagged package cleanup script and workflow by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/494
- feat(agent-sandbox): add pi-sandbox, pty-supervisor, and Web-only sandbox-control with auto-suspend by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/493

## [v0.18.2](https://github.com/nakatanakatana/mytools/compare/v0.18.1...v0.18.2) - 2026-12-13

### Maintenance & Others
- feat(sandbox-control): migrate GitHub Device Flow to credential-broker by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/491
- ci: reduce workflow execution time and avoid cache eviction by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/490

## [v0.18.1](https://github.com/nakatanakatana/mytools/compare/v0.18.0...v0.18.1) - 2026-12-13

### Maintenance & Others
- feat(credential-broker): add Slack OAuth Token Rotation provider by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/488
- Update github.com/envoyproxy/go-control-plane/envoy digest to eaae2ef by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/487

## [v0.18.0](https://github.com/nakatanakatana/mytools/compare/v0.17.0...v0.18.0) - 2026-12-13

### Features 🚀
- feat(agent-sandbox): add owner-scoped sandbox-control and credential-broker by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/482
### Maintenance & Others
- Update aquaproj/aqua-installer action to v4.2.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/467
- Update module github.com/ncruces/go-sqlite3 to v0.39.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/469
- Update dependency golangci/golangci-lint to v2.16.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/468
- Update module golang.org/x/net to v0.65.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/471
- Update dependency goreleaser/goreleaser to v2.20.6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/474
- Update dependency aquaproj/aqua-registry to v4.600.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/475
- Update dependency aquaproj/aqua-registry to v4.601.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/477
- Update dependency aquaproj/aqua-renovate-config to v2.16.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/479
- Update module github.com/moznion/go-sqletch to v0.0.12 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/478
- Update dependency aquaproj/aqua-registry to v4.602.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/480
- Update golang:1.27 Docker digest to 69a6673 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/459
- Update dependency aquaproj/aqua-registry to v4.603.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/481
- Update module sigs.k8s.io/agent-sandbox to v1.0.14 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/484
- Update module google.golang.org/grpc to v1.86.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/485
- Update k8s.io/utils digest to 0fdc4ec by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/466
- Update google.golang.org/genproto/googleapis/rpc digest to ec42e8b by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/483
- Update github.com/envoyproxy/go-control-plane/envoy digest to d967856 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/486

## [v0.17.0](https://github.com/nakatanakatana/mytools/compare/v0.16.0...v0.17.0) - 2026-12-09

### Maintenance & Others
- Update aquaproj/aqua-installer action to v4.2.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/454
- Update opentelemetry-go monorepo to v1.48.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/456
- Update dependency aquaproj/aqua-registry to v4.597.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/455
- Update dependency aquaproj/aqua-registry to v4.598.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/458
- Update module github.com/benbjohnson/litestream to v0.5.20 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/461
- Update module golang.org/x/net to v0.64.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/462
- Update dependency golang/go to v1.27.5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/460
- Update dependency aquaproj/aqua-registry to v4.599.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/463
- Update kubernetes monorepo to v0.37.4 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/465
- refactor(otel): migrate manual instrumentation to otelc by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/464

## [v0.16.0](https://github.com/nakatanakatana/mytools/compare/v0.15.1...v0.16.0) - 2026-12-07

### Maintenance & Others
- Update dependency aquaproj/aqua-registry to v4.595.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/437
- Update module github.com/sqldef/sqldef/v3 to v3.11.31 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/439
- Update dependency aquaproj/aqua-registry to v4.596.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/440
- Update module github.com/moznion/go-sqletch to v0.0.10 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/441
- Update module github.com/ncruces/go-sqlite3 to v0.38.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/442
- perf(nostr-relay): tune SQLite pragmas, optimize queries, and streamline writes by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/443
- Update module github.com/benbjohnson/litestream to v0.5.19 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/447
- Update module github.com/coder/websocket to v1.8.16 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/448
- Update dependency goreleaser/goreleaser to v2.20.5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/446
- Update module go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp to v0.73.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/451
- Update module github.com/mmcdole/gofeed to v1.7.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/450
- Update module modernc.org/sqlite to v1.64.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/453
- Update golang:1.27 Docker digest to 6c84d96 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/444
- Update module github.com/moznion/go-sqletch to v0.0.11 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/449
- Update module golang.org/x/crypto to v0.60.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/452
- Update k8s.io/utils digest to 229abab by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/445

## [v0.15.1](https://github.com/nakatanakatana/mytools/compare/v0.15.0...v0.15.1) - 2026-11-26

### Maintenance & Others
- fix(otel): record http.route and span name from ServeMux pattern by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/435

## [v0.15.0](https://github.com/nakatanakatana/mytools/compare/v0.14.0...v0.15.0) - 2026-11-26

### Maintenance & Others
- Update dependency aquaproj/aqua-registry to v4.593.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/427
- refactor(nostr-relay): use go-sqletch for dynamic QueryEvents queries by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/429
- Update golang:1.27 Docker digest to 5f1b98f by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/426
- Update module charm.land/wish/v2 to v2.0.6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/431
- Update kubernetes monorepo to v0.37.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/430
- Update module github.com/ncruces/go-sqlite3 to v0.38.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/432
- Update dependency aquaproj/aqua-registry to v4.594.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/433
- feat(otel): add OpenTelemetry tracing to nostr-bridge and nostr-relay by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/434

## [v0.14.0](https://github.com/nakatanakatana/mytools/compare/v0.13.3...v0.14.0) - 2026-11-24

### Maintenance & Others
- chore(deps): update aquaproj/aqua-installer action to v4.1.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/422
- chore(deps): update gcr.io/distroless/static docker digest to 4c2cd1d by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/421
- chore(deps): update dependency aquaproj/aqua-registry to v4.592.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/424
- perf(nostr-relay): split SQLite read/write pools and index event tags by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/425

## [v0.13.3](https://github.com/nakatanakatana/mytools/compare/v0.13.2...v0.13.3) - 2026-11-22

### Maintenance & Others
- fix(sandbox-control): move control UI under /_control and redirect /preview to / for SPA routing by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/419

## [v0.13.2](https://github.com/nakatanakatana/mytools/compare/v0.13.1...v0.13.2) - 2026-11-22

### Maintenance & Others
- fix(sandbox-control): add preview cookie fallback, SSE flushing, and warm-pool standby filter by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/416
- fix(deps): update module modernc.org/sqlite to v1.63.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/418

## [v0.13.1](https://github.com/nakatanakatana/mytools/compare/v0.13.0...v0.13.1) - 2026-11-22

### Maintenance & Others
- feat(sandbox-control): add GitHub App Device Flow authentication by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/414

## [v0.13.0](https://github.com/nakatanakatana/mytools/compare/v0.12.6...v0.13.0) - 2026-11-22

### Maintenance & Others
- fix(deps): update module sigs.k8s.io/controller-runtime to v0.25.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/397
- chore(deps): update actions/setup-go action to v7.1.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/399
- chore(deps): update dependency aquaproj/aqua-registry to v4.588.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/400
- chore(deps): update dependency aquaproj/aqua-registry to v4.589.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/401
- fix(deps): update module golang.org/x/net to v0.63.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/402
- chore(deps): update actions/create-github-app-token digest to f418cff by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/403
- chore(deps): update golang:1.27 docker digest to 205c763 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/396
- chore(deps): update dependency goreleaser/goreleaser to v2.20.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/404
- chore(deps): update dependency aquaproj/aqua-registry to v4.590.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/405
- fix(deps): update module github.com/ncruces/go-sqlite3 to v0.38.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/407
- chore(deps): update dependency aquaproj/aqua-registry to v4.591.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/409
- feat(sandbox-control): add single-binary control plane, preview proxy, and SSH gateway by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/408
- fix(deps): update module github.com/charmbracelet/ssh to v0.4.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/410
- fix(sandbox-control): migrate to charm.land/wish/v2 and charm.land/ssh by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/412

## [v0.12.6](https://github.com/nakatanakatana/mytools/compare/v0.12.5...v0.12.6) - 2026-11-15

### Maintenance & Others
- fix(deps): update module golang.org/x/sync to v0.25.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/380
- ci(docker): build mytools first and reuse cache for individual tools by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/382
- chore(deps): update dependency golang/go to v1.27.4 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/384
- chore(deps): update dependency goreleaser/goreleaser to v2.20.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/386
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.30 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/387
- chore(deps): update dependency aquaproj/aqua-registry to v4.584.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/388
- fix(deps): update module golang.org/x/crypto to v0.59.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/389
- chore(deps): update golang:1.27 docker digest to ec47ea3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/385
- fix(deps): update fiatjaf.com/nostr digest to 26892fc by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/383
- chore(deps): update dependency goreleaser/goreleaser to v2.20.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/390
- chore(deps): update dependency aquaproj/aqua-registry to v4.585.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/392
- chore(deps): update gcr.io/distroless/static docker digest to 1a64f46 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/391
- chore(deps): update dependency aquaproj/aqua-renovate-config to v2.15.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/394
- chore(deps): update dependency aquaproj/aqua-registry to v4.586.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/393
- chore(deps): update dependency aquaproj/aqua-registry to v4.587.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/395

## [v0.12.5](https://github.com/nakatanakatana/mytools/compare/v0.12.4...v0.12.5) - 2026-11-09

### Maintenance & Others
- feat(nostr-bridge): delay transient error alerts with grace period and notify reauth immediately by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/378

## [v0.12.4](https://github.com/nakatanakatana/mytools/compare/v0.12.3...v0.12.4) - 2026-11-08

### Maintenance & Others
- chore(deps): update dependency aquaproj/aqua-renovate-config to v2.14.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/341
- chore(deps): update dependency aquaproj/aqua-registry to v4.577.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/343
- chore(deps): update dependency aquaproj/aqua-registry to v4.578.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/345
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.28 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/347
- chore(deps): update dependency k1low/octocov to v0.83.4 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/348
- fix(deps): update module golang.org/x/net to v0.62.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/349
- chore(deps): update dependency aquaproj/aqua-registry to v4.579.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/350
- chore(deps): update golang:1.27 docker digest to b760209 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/346
- fix(deps): update fiatjaf.com/nostr digest to 252a038 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/344
- fix(deps): update kubernetes monorepo to v0.37.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/351
- chore(deps): update golang:1.27 docker digest to 2920bb1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/352
- fix(deps): update fiatjaf.com/nostr digest to 2b54a33 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/353
- chore(deps): update dependency golangci/golangci-lint to v2.15.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/322
- fix(deps): update module github.com/ncruces/go-sqlite3 to v0.36.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/355
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.29 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/356
- fix(deps): update fiatjaf.com/nostr digest to 6cc50f1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/354
- fix(deps): update module modernc.org/sqlite to v1.61.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/357
- chore(deps): update dependency aquaproj/aqua-registry to v4.580.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/360
- chore(deps): update dependency aquaproj/aqua-registry to v4.581.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/361
- chore(deps): update dependency aquaproj/aqua-registry to v4.581.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/362
- chore(deps): update dependency aquaproj/aqua to v2.66.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/364
- chore(deps): update dependency aqua to v2.66.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/363
- fix(deps): update module github.com/caarlos0/env/v11 to v11.4.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/365
- fix(deps): update module github.com/benbjohnson/litestream to v0.5.18 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/367
- chore(deps): update dependency goreleaser/goreleaser to v2.20.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/368
- chore(deps): update dependency aqua to v2.66.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/370
- chore(deps): update dependency aquaproj/aqua to v2.66.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/371
- chore(deps): update dependency k1low/octocov to v0.83.5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/372
- chore(deps): update docker/login-action action to v4.8.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/373
- chore(deps): update dependency aquaproj/aqua-registry to v4.582.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/374
- fix(deps): update module github.com/ncruces/go-sqlite3 to v0.37.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/376
- chore(deps): update dependency aquaproj/aqua-registry to v4.583.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/375
- fix(deps): update module modernc.org/sqlite to v1.62.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/377
- chore(deps): update golang:1.27 docker digest to e519d3b by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/369
- chore(deps): update songmu/tagpr digest to 047aec4 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/366
- fix(deps): update fiatjaf.com/nostr digest to 96f8989 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/359
- chore(deps): update gcr.io/distroless/static docker digest to 4488103 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/358

## [v0.12.3](https://github.com/nakatanakatana/mytools/compare/v0.12.2...v0.12.3) - 2026-10-24

### Maintenance & Others
- chore(deps): update goreleaser/goreleaser-action action to v7.3.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/314
- fix(deps): update module github.com/godbus/dbus/v5 to v5.2.4 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/318
- chore(deps): update dependency aquaproj/aqua-registry to v4.575.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/319
- fix(deps): update fiatjaf.com/nostr digest to a42e7be by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/320
- chore(deps): update moznion/cccc-action digest to 1d53138 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/317
- chore(deps): update actions/create-github-app-token digest to 64ab729 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/316
- chore(deps): update songmu/tagpr digest to 1fcd729 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/323
- fix(deps): update fiatjaf.com/nostr digest to d56c990 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/321
- chore(deps): update dependency golang/go to v1.27.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/325
- fix(deps): update module modernc.org/sqlite to v1.61.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/326
- chore(deps): update gcr.io/distroless/static docker digest to 034df5c by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/324
- chore(deps): update dependency aqua to v2.65.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/328
- chore(deps): update dependency aquaproj/aqua to v2.65.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/329
- chore(deps): update dependency aquaproj/aqua to v2.65.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/332
- chore(deps): update aquaproj/aqua-installer action to v4.1.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/330
- chore(deps): update dependency aqua to v2.65.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/331
- chore(deps): update dependency goreleaser/goreleaser to v2.19.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/333
- chore(deps): update docker/login-action action to v4.7.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/336
- chore(deps): update dependency aquaproj/aqua-registry to v4.576.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/338
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.27 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/339
- fix(ff): resolve 500 error on HEAD request and forward non-cacheable methods by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/340
- chore(deps): update songmu/tagpr digest to e1250d6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/334
- chore(deps): update gcr.io/distroless/static docker digest to 15f8637 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/337
- chore(deps): update golang:1.27 docker digest to f20d83a by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/295
- fix(deps): update fiatjaf.com/nostr digest to 83d05c5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/327
- fix(deps): update k8s.io/utils digest to ca04ba5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/335

## [v0.12.2](https://github.com/nakatanakatana/mytools/compare/v0.12.1...v0.12.2) - 2026-10-12

### Maintenance & Others
- chore(deps): update songmu/tagpr digest to 0c4eb5a by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/296
- chore(deps): update dependency aquaproj/aqua-registry to v4.574.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/311
- fix(deps): update module github.com/godbus/dbus/v5 to v5.2.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/312
- chore(deps): update dependency aquaproj/aqua-registry to v4.574.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/313

## [v0.12.1](https://github.com/nakatanakatana/mytools/compare/v0.12.0...v0.12.1) - 2026-10-10

### Maintenance & Others
- fix(deps): update fiatjaf.com/nostr digest to 685c38f by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/288
- chore(deps): update dependency aquaproj/aqua-registry to v4.572.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/290
- chore(deps): update aquaproj/aqua-installer action to v4.1.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/292
- chore(deps): update dependency aqua to v2.64.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/293
- chore(deps): update dependency aquaproj/aqua to v2.64.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/294
- chore(deps): update golang:1.27 docker digest to 1e93e00 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/291
- chore(deps): update dependency aquaproj/aqua-registry to v4.573.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/297
- chore(deps): update actions/upload-artifact action to v7.0.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/299
- chore(deps): update actions/download-artifact action to v8.0.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/298
- chore(deps): update dependency k1low/octocov to v0.83.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/300
- fix(deps): update module golang.org/x/net to v0.60.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/302
- chore(deps): update dependency golang/go to v1.27.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/301
- chore(deps): update dependency aquaproj/aqua-registry to v4.573.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/303
- chore(deps): update dependency goreleaser/goreleaser to v2.18.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/304
- chore(deps): update dependency k1low/octocov to v0.83.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/306
- fix(deps): update module golang.org/x/sync to v0.24.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/307
- fix(deps): update module golang.org/x/crypto to v0.58.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/308
- fix(deps): update module golang.org/x/net to v0.61.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/309
- fix(wsl-keyring): prevent duplicate tags and clean up deleted in-flight async saves by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/305

## [v0.12.0](https://github.com/nakatanakatana/mytools/compare/v0.11.0...v0.12.0) - 2026-10-04

### Maintenance & Others
- chore(deps): update dependency k1low/octocov to v0.82.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/267
- chore(deps): update dependency k1low/octocov to v0.82.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/269
- fix(deps): update fiatjaf.com/nostr digest to cf8167e by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/260
- chore(deps): update dependency k1low/octocov to v0.83.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/270
- chore(deps): update dependency aquaproj/aqua-registry to v4.568.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/271
- chore(deps): update dependency k1low/octocov to v0.83.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/274
- fix(deps): update module modernc.org/sqlite to v1.60.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/275
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.25 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/276
- fix(deps): update module modernc.org/sqlite to v1.60.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/278
- chore(deps): update moznion/cccc-action digest to f766d74 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/272
- fix(deps): update fiatjaf.com/nostr digest to 58e4c71 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/273
- chore(deps): update songmu/tagpr digest to 967f2ab by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/277
- chore(deps): update dependency aquaproj/aqua-registry to v4.569.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/279
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.26 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/281
- chore(deps): update dependency aquaproj/aqua-registry to v4.570.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/283
- fix(deps): update module sigs.k8s.io/controller-runtime to v0.25.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/282
- chore(deps): update dependency aquaproj/aqua-registry to v4.571.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/285
- refactor: simplify codebase across multiple packages by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/286

## [v0.11.0](https://github.com/nakatanakatana/mytools/compare/v0.10.2...v0.11.0) - 2026-09-25

### Maintenance & Others
- chore(deps): update dependency k1low/octocov to v0.77.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/219
- fix(deps): update module golang.org/x/sync to v0.23.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/221
- fix(deps): update module golang.org/x/crypto to v0.57.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/222
- fix(deps): update module golang.org/x/net to v0.59.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/223
- chore(deps): update dependency aquaproj/aqua-registry to v4.559.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/225
- chore(deps): update dependency k1low/octocov to v0.78.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/226
- fix(deps): update module github.com/superfly/ltx to v0.5.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/227
- chore(deps): update dependency aquaproj/aqua-registry to v4.560.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/228
- chore(deps): update golang:1.27 docker digest to f44f6e8 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/224
- chore(deps): update dependency aquaproj/aqua-registry to v4.561.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/229
- fix(deps): update module sigs.k8s.io/controller-runtime to v0.25.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/231
- chore(deps): update dependency aquaproj/aqua-registry to v4.562.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/232
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.21 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/234
- chore(deps): update dependency aquaproj/aqua to v2.63.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/236
- chore(deps): update docker/build-push-action action to v7.4.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/237
- chore(deps): update dependency aqua to v2.63.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/235
- fix(deps): update module modernc.org/sqlite to v1.59.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/239
- chore(deps): update docker/setup-buildx-action action to v4.4.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/238
- chore(deps): update dependency aquaproj/aqua-registry to v4.563.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/240
- chore(deps): update gcr.io/distroless/static docker digest to 5813399 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/230
- fix(deps): update fiatjaf.com/nostr digest to 27e395a by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/233
- chore(deps): update docker/setup-buildx-action action to v4.4.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/241
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.22 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/243
- fix(deps): update module github.com/ncruces/go-sqlite3 to v0.35.5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/242
- chore(deps): update dependency aquaproj/aqua-registry to v4.564.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/244
- chore(deps): update dependency goreleaser/goreleaser to v2.18.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/245
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.23 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/246
- chore(deps): update dependency k1low/octocov to v0.79.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/249
- chore(deps): update golang:1.27 docker digest to 1cfcdb1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/248
- chore(deps): update dependency ubuntu to v26 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/247
- chore(deps): update golang:1.27 docker digest to 3680233 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/250
- ci: cache Go and Docker build outputs by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/251
- chore(deps): update dependency aquaproj/aqua-registry to v4.565.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/252
- chore(deps): update dependency k1low/octocov to v0.80.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/253
- chore(deps): update dependency k1low/octocov to v0.80.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/254
- chore(deps): update dependency aquaproj/aqua-registry to v4.566.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/256
- chore(deps): update songmu/tagpr digest to bca0c78 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/255
- chore(deps): update songmu/tagpr digest to 2afc990 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/257
- fix(deps): update kubernetes monorepo to v0.37.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/258
- fix(deps): update module github.com/ncruces/go-sqlite3 to v0.35.6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/259
- chore(deps): update dependency aquaproj/aqua-registry to v4.567.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/262
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.24 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/261
- fix(deps): update module github.com/mmcdole/gofeed to v1.5.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/264
- chore(deps): update dependency golangci/golangci-lint to v2.14.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/263
- fix: wsl-kerying cache by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/265
- chore(deps): update dependency k1low/octocov to v0.81.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/266

## [v0.10.2](https://github.com/nakatanakatana/mytools/compare/v0.10.1...v0.10.2) - 2026-09-06

### Maintenance & Others
- chore(deps): update dependency goreleaser/goreleaser to v2.18.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/216
- Scope nostr-bridge setup controls to each provider by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/218

## [v0.10.1](https://github.com/nakatanakatana/mytools/compare/v0.10.0...v0.10.1) - 2026-09-05

### Maintenance & Others
- chore(deps): update dependency k1low/octocov to v0.76.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/213
- fix(nostr-bridge): make UI redirect URL optional by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/215

## [v0.10.0](https://github.com/nakatanakatana/mytools/compare/v0.9.0...v0.10.0) - 2026-09-03

### Features 🚀
- feat(nostr-bridge): add private sync status web frontend by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/209
### Maintenance & Others
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.20 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/174
- chore(deps): update golang docker tag to v1.27 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/177
- fix(deps): update module modernc.org/sqlite to v1.57.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/178
- fix(deps): update module github.com/stretchr/testify to v1.12.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/175
- chore(deps): update dependency golangci/golangci-lint to v2.13.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/180
- chore(deps): update dependency aquaproj/aqua-registry to v4.554.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/181
- fix(deps): update module github.com/mmcdole/gofeed to v1.4.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/182
- chore(deps): update dependency golangci/golangci-lint to v2.13.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/183
- fix(deps): update kubernetes monorepo to v0.36.4 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/184
- chore(deps): update gcr.io/distroless/static docker digest to f2ea270 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/185
- ci: introduce tagpr for automated releases by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/186
- chore(deps): pin dependencies by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/188
- ci: fix aqua-checksums update order in autofix.ci workflow by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/189
- chore(deps): update dependency golang/go to v1.27.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/176
- chore(deps): update golang:1.27 docker digest to 65b6f28 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/179
- chore(deps): update dependency goreleaser/goreleaser to v2.18.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/191
- fix(deps): update fiatjaf.com/nostr digest to 3b0aedd by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/190
- chore(deps): update dependency aquaproj/aqua-registry to v4.555.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/194
- chore(deps): update golang:1.27 docker digest to 0ecdc2a by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/192
- chore(deps): update songmu/tagpr digest to 242e229 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/193
- chore(deps): update dependency aquaproj/aqua-registry to v4.556.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/196
- chore(deps): update dependency golangci/golangci-lint to v2.13.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/197
- chore(deps): update dependency aquaproj/aqua-registry to v4.557.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/199
- chore(deps): update dependency aquaproj/aqua-registry to v4.558.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/200
- chore(deps): update golang:1.27 docker digest to 4013ae0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/201
- fix(deps): update fiatjaf.com/nostr digest to 220d220 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/198
- fix(deps): update kubernetes monorepo to v0.37.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/195
- fix(deps): update module github.com/benbjohnson/litestream to v0.5.17 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/202
- chore(deps): update dependency aquaproj/aqua-registry to v4.558.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/204
- fix(deps): update module github.com/ncruces/go-sqlite3 to v0.35.4 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/205
- chore(deps): update dependency golang/go to v1.27.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/206
- fix(deps): update module modernc.org/sqlite to v1.58.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/208
- fix(deps): update module golang.org/x/crypto to v0.56.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/210
- fix(deps): update module sigs.k8s.io/controller-runtime to v0.25.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/212
- chore(deps): update songmu/tagpr digest to 7ebae2d by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/211
- chore(deps): update golang:1.27 docker digest to 512690a by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/207
- fix(deps): update fiatjaf.com/nostr digest to 316ef65 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/203

## [v0.9.0](https://github.com/nakatanakatana/mytools/compare/v0.8.0...v0.9.0) - 2026-08-19

- fix(deps): update module github.com/ncruces/go-sqlite3 to v0.35.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/158
- fix(deps): update module github.com/nakatanakatana/mytools to v0.8.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/157
- feat(litestream-vfs): follow latest replica snapshots by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/160
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.19 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/159
- fix(deps): update module github.com/mmcdole/gofeed to v1.4.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/162
- chore(deps): update dependency golang/go to v1.26.6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/165
- fix(deps): update module github.com/stretchr/testify to v1.12.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/166
- fix(deps): update k8s.io/utils digest to cf1189d by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/146
- chore(deps): update golang:1.26 docker digest to 0d1d3a7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/151
- chore(deps): update dependency aquaproj/aqua-registry to v4.548.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/152
- test: stabilize concurrent timeout checks by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/168
- chore(deps): update dependency aquaproj/aqua-registry to v4.553.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/169
- ci: run go mod tidy across all modules in autofix.ci workflow by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/170
- fix(deps): update module golang.org/x/crypto to v0.55.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/163
- fix(deps): update fiatjaf.com/nostr digest to 5c706cc by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/161
- fix(deps): update module golang.org/x/net to v0.58.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/164
- refactor: consolidate consumer example module by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/171
- chore(deps): update docker/setup-buildx-action action to v4.3.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/172
- Reject multi-pod workloads with Litestream replication by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/167

## [v0.8.0](https://github.com/nakatanakatana/mytools/compare/v0.7.0...v0.8.0) - 2026-08-05

- fix(deps): update kubernetes monorepo to v0.36.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/147
- fix(deps): update module modernc.org/sqlite to v1.56.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/150
- fix(litestream/integration): prevent rate limiter deadline failure in negative observation by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/154
- Add CGO-free Litestream VFS consumer verification by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/153
- fix(deps): update module github.com/benbjohnson/litestream to v0.5.16 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/155

## [v0.7.0](https://github.com/nakatanakatana/mytools/compare/v0.6.7...v0.7.0) - 2026-08-02

- chore(deps): update dependency aquaproj/aqua to v2.62.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/138
- chore(deps): update dependency aquaproj/aqua-registry to v4.545.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/139
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.18 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/140
- chore(deps): update dependency aquaproj/aqua-registry to v4.546.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/143
- fix(deps): update fiatjaf.com/nostr digest to a808072 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/141
- chore(deps): update dependency aquaproj/aqua to v2.62.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/144
- chore(deps): update dependency aquaproj/aqua-registry to v4.547.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/145
- Add Litestream Kubernetes controller by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/142

## [v0.6.7](https://github.com/nakatanakatana/mytools/compare/v0.6.6...v0.6.7) - 2026-07-29

- chore(deps): update docker/login-action action to v4.6.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/137

## [v0.6.6](https://github.com/nakatanakatana/mytools/compare/v0.6.5...v0.6.6) - 2026-07-29

- feat(ff): migrate ff project to cmd/ff by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/123
- fix(deps): update fiatjaf.com/nostr digest to 7e62af9 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/118
- chore(deps): update docker/login-action action to v4.5.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/124
- chore(deps): update dependency aquaproj/aqua-registry to v4.542.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/125
- chore(deps): update docker/login-action action to v4.5.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/126
- chore(deps): update dependency aquaproj/aqua-registry to v4.543.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/128
- chore(deps): update dependency goreleaser/goreleaser to v2.17.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/129
- chore(deps): update dependency k1low/octocov to v0.75.11 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/130
- chore(deps): update dependency aquaproj/aqua-registry to v4.544.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/131
- chore(deps): update dependency k1low/octocov to v0.75.12 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/132
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.17 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/133
- chore(deps): update k1low/octocov-action action to v1.5.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/134
- chore(deps): update docker/login-action action to v4.5.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/135
- fix(deps): update module modernc.org/sqlite to v1.55.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/136
- feat(bridge): support background OAuth refresh maintenance and refine readiness handling by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/127

## [v0.6.5](https://github.com/nakatanakatana/mytools/compare/v0.6.4...v0.6.5) - 2026-07-22

- fix(nostr-bridge): order replaceable events by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/122

## [v0.6.4](https://github.com/nakatanakatana/mytools/compare/v0.6.3...v0.6.4) - 2026-07-22

- fix(mastodon): harden OAuth token requests by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/121

## [v0.6.3](https://github.com/nakatanakatana/mytools/compare/v0.6.2...v0.6.3) - 2026-07-22

- chore(deps): update golang:1.26 docker digest to 3aff665 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/109
- chore(deps): update moznion/cccc-action digest to 4df3f72 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/103
- fix(deps): update fiatjaf.com/nostr digest to c205ed4 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/46
- chore(deps): update actions/checkout action to v7.0.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/114
- fix(deps): update module github.com/sqldef/sqldef/v3 to v3.11.16 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/115
- chore(deps): update dependency aquaproj/aqua-registry to v4.540.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/116
- chore(deps): update dependency aquaproj/aqua to v2.62.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/117
- chore(deps): update dependency aquaproj/aqua-registry to v4.541.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/120
- feat(nostr-bridge): provider token lifecycle and IPv4 transport by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/119

## [v0.6.2](https://github.com/nakatanakatana/mytools/compare/v0.6.1...v0.6.2) - 2026-07-20

- fix(nostr-bridge): classify Mastodon OAuth transport errors by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/113

## [v0.6.1](https://github.com/nakatanakatana/mytools/compare/v0.6.0...v0.6.1) - 2026-07-20

- fix(deps): update module golang.org/x/net to v0.57.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/111
- fix(nostr-bridge): add safe Mastodon OAuth diagnostics by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/112

## [v0.6.0](https://github.com/nakatanakatana/mytools/compare/v0.5.5...v0.6.0) - 2026-07-20

- chore(deps): update dependency k1low/octocov to v0.75.10 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/110
- feat(nostr-bridge): add Mastodon source by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/105

## [v0.5.5](https://github.com/nakatanakatana/mytools/compare/v0.5.4...v0.5.5) - 2026-07-20

- fix(nostr-bridge): preserve Bluesky post links by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/108

## [v0.5.4](https://github.com/nakatanakatana/mytools/compare/v0.5.3...v0.5.4) - 2026-07-20

- fix(nostr-bridge): request Bluesky RPC scopes by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/107

## [v0.5.3](https://github.com/nakatanakatana/mytools/compare/v0.5.2...v0.5.3) - 2026-07-20

- Fix Bluesky PDS DPoP authentication and sync diagnostics by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/106

## [v0.5.2](https://github.com/nakatanakatana/mytools/compare/v0.5.1...v0.5.2) - 2026-07-19

- Retry OAuth requests after DPoP nonce challenges by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/104

## [v0.5.1](https://github.com/nakatanakatana/mytools/compare/v0.5.0...v0.5.1) - 2026-07-19

- Update module github.com/coder/websocket to v1.8.15 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/100
- Add cccc code metrics to CI by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/101
- Fix Bluesky OAuth endpoint discovery by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/102

## [v0.5.0](https://github.com/nakatanakatana/mytools/compare/v0.4.0...v0.5.0) - 2026-07-19

- Update dependency aquaproj/aqua-registry to v4.524.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/43
- Update golang:1.26 Docker digest to 87a41d2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/44
- Update fiatjaf.com/nostr digest to bd9746b by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/45
- Update aquaproj/aqua-renovate-config to v2.13.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/47
- Update dependency aquaproj/aqua-registry to v4.524.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/48
- Update dependency aquaproj/aqua to v2.60.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/51
- Update golang:1.26 Docker digest to 792443b by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/50
- Update dependency aquaproj/aqua-registry to v4.525.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/49
- Update dependency aquaproj/aqua-registry to v4.526.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/52
- Update actions/checkout action to v7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/53
- Update aquaproj/aqua-installer action to v4.0.5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/54
- Update actions/setup-go action to v6.5.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/57
- Update dependency aquaproj/aqua-registry to v4.527.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/55
- Update actions/cache action to v6 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/56
- Update golang:1.26 Docker digest to 32c0e6e by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/58
- Update actions/cache action to v6.1.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/60
- Update goreleaser/goreleaser-action action to v7.2.3 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/61
- Update golang:1.26 Docker digest to f96cc55 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/62
- Update docker/build-push-action action to v7.3.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/63
- Update docker/setup-buildx-action action to v4.2.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/66
- Update docker/metadata-action action to v6.2.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/65
- Update docker/login-action action to v4.3.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/64
- Update dependency aquaproj/aqua-registry to v4.528.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/59
- Update docker/login-action action to v4.4.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/68
- Update dependency aquaproj/aqua-registry to v4.530.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/67
- Update dependency goreleaser/goreleaser to v2.17.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/69
- Update dependency aquaproj/aqua-registry to v4.531.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/70
- Update dependency k1LoW/octocov to v0.75.9 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/74
- Update golang:1.26 Docker digest to b900de9 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/73
- Update dependency golang/go to v1.26.5 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/72
- Update module golang.org/x/sync to v0.22.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/75
- Update dependency aquaproj/aqua-registry to v4.532.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/71
- Update module golang.org/x/crypto to v0.54.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/77
- Update dependency aquaproj/aqua to v2.60.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/80
- Add Herdr tab info plugin by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/81
- Update golang:1.26 Docker digest to 079e598 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/79
- Update gcr.io/distroless/static Docker digest to d5f030c by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/78
- Update dependency aquaproj/aqua-registry to v4.533.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/76
- Add process display modes by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/82
- Prioritize active tab label updates by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/84
- feat(tabinfo): configure environment label values by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/85
- Update dependency aquaproj/aqua-registry to v4.534.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/83
- Update dependency aquaproj/aqua to v2.61.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/87
- Update gcr.io/distroless/static Docker digest to 9197324 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/89
- Update golang:1.26 Docker digest to 983a082 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/88
- Update dependency aquaproj/aqua-registry to v4.536.1 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/86
- Update golang:1.26 Docker digest to d52df9c by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/91
- Update dependency aquaproj/aqua-registry to v4.537.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/90
- add verify aqua-checksums by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/93
- feat: configure tabinfo label items and separators by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/96
- Update dependency aquaproj/aqua to v2.62.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/97
- docs: update tabinfo configuration by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/98
- Update actions/setup-go action to v7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/95
- Update golang:1.26 Docker digest to ae5a231 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/94
- Update dependency aquaproj/aqua-registry to v4.539.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/92
- feat: add private Bluesky-to-Nostr bridge by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/99

## [v0.4.0](https://github.com/nakatanakatana/mytools/compare/v0.3.8...v0.4.0) - 2026-06-10

- [codex] Test wsl-keyring D-Bus op command sequences by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/32
- Update dependency aquaproj/aqua-registry to v4.520.2 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/33
- [codex] Simplify wsl-keyring auth cache checks by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/34
- Update dependency aquaproj/aqua-registry to v4.521.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/35
- Update dependency aquaproj/aqua-registry to v4.522.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/36
- Update module golang.org/x/crypto to v0.53.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/37
- Update module golang.org/x/sync to v0.21.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/38
- Update dependency aquaproj/aqua to v2.60.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/40
- Update golang:1.26 Docker digest to 11fd8f7 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/41
- Update dependency aquaproj/aqua-registry to v4.523.0 by @renovate[bot] in https://github.com/nakatanakatana/mytools/pull/39
- [codex] add nostr relay by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/42

## [v0.3.8](https://github.com/nakatanakatana/mytools/compare/v0.3.7...v0.3.8) - 2026-06-04

- [codex] Avoid reading secrets before SetSecret writes by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/31

## [v0.3.7](https://github.com/nakatanakatana/mytools/compare/v0.3.6...v0.3.7) - 2026-06-04

- [codex] Stop preflighting wsl-keyring op commands by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/30

## [v0.3.6](https://github.com/nakatanakatana/mytools/compare/v0.3.5...v0.3.6) - 2026-06-03

- [codex] Allow interactive op auth for wsl-keyring writes by @nakatanakatana in https://github.com/nakatanakatana/mytools/pull/29

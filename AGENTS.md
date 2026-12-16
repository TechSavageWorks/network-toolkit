# Network Toolkit standing instructions

## Where the full rules are

This file holds only what every change needs. The detailed rules, gotchas and feature notes that used to be here were moved word for word to [`docs/agents/`](docs/agents/README.md) on 2026-12-15; they still apply. **Before you change a feature, search `docs/agents/` for the feature, file or function you are touching and read what it says.** New detailed rules go there too, as numbered rules in `docs/agents/rules/` with a line in [the index](docs/agents/README.md); keep this file under 16,000 characters (CI checks it, `docs/REPOSITORY_STANDARDS.md` section 5).

## Standing release rules

Follow the [shared release standard](https://github.com/TechSavageWorks/.github/blob/main/docs/CROSS_AGENT_HANDOFF.md#standing-release-rules) for every release. Where this app ships on Windows, build, validate, sign as required, publish, and verify its Windows release before starting the related README, tour, screenshots, or demo. Required release metadata stays in the release path. For apps without a Windows deliverable, ship the primary deliverable first.

Reduce runner wait, reuse only matching verified results, cache pinned dependencies and compiler outputs where safe, and run independent work in parallel. Aim for 5–8 minutes from release start to verified publication where feasible, without skipping required tests, signing, or platform checks.

## Authority and scope
Read [docs/UX_POLISH_PLAN.md](docs/UX_POLISH_PLAN.md) first. It is the owner's authoritative UX plan; follow [docs/DEVELOPMENT_ROADMAP.md](docs/DEVELOPMENT_ROADMAP.md) for phase status. Historical plans in docs/archive/ are not active requirements. Read docs/DEVELOPMENT_HANDOFF.md for current progress.

**Never prepend release records to AGENTS.md or README.md.** Keep release history in CHANGELOG.md and per-release technical evidence in docs/releases/ or existing docs/RELEASE###_HANDOFF.md files.

## Working with the owner
- **Active release channel (owner, 2026-12-07):** Starting with v1.21.150, publish full stable releases until the owner says otherwise. This supersedes earlier beta-only publication directions. Keep `docs/RELEASE_CHANNEL.txt` and `updateBuildChannel` on `stable`, confirm the published release is not a prerelease, and verify the Stable updater selects it. Do not relabel historical betas or relax signing and test gates.
- The owner has given standing approval to publish new releases when their required release checks pass. Proceed through publication and verification without asking for release confirmation again.
- Publish a release as soon as a finished fix passes its required checks. Keep unfinished work on its own branch. A broader integration draft does not hold a verified fix back.
- Windows is the priority package. Build the Windows programs first, prioritize Windows installer, portable, updater and signing issues, and lead progress updates and release announcements with the Windows download. Keep the required Linux assets and release checks.
- Merge and publish without asking (owner, 2026-12-06: "always merge and never ask"): once a pull request's required checks are green, merge it and publish the release. Never hold a green PR for the owner to test first and never post an approval question for a merge or a release; say what still needs a check on a real machine and ship anyway.
- Version numbers: several sessions prepare releases in parallel. Take the next unused number only right before merging, after checking live main, existing tags, published releases and active release work and bump `internal/model/model.go`, `package.json`, `web/index.html`, `docs/README.txt` and `scripts/build_windows_resources.py` (then regenerate the `.syso` files) in that last commit; never reserve a number ahead of time, because the updater skips anything older than what is already out.
- Server floor: Windows Server 2016 / Windows 10 (Go does not run on Server 2012). Known gaps on 2016: Packet Monitor (netsh trace fallback above) and local shells (ConPTY).
- Handoff between AI tools (Claude Code, ChatGPT/Codex, any other): GitHub is the only shared record. Start with the **Takeover brief** at the top of [docs/DEVELOPMENT_HANDOFF.md](docs/DEVELOPMENT_HANDOFF.md), keep it current in every PR that changes what is in flight, and follow the Cloud agent handoffs standard at the end of this file: one writer per branch, push small checkpoints, record the exact commit, checks run and the next step in the PR, and never repeat checks that already passed on the same commit.
- When the owner's input or decision is needed, when a release has been published, or when work is waiting on the owner, start that message with a bold, clearly marked line (for example **ACTION NEEDED:**, **PUBLISHED:** or **WAITING ON YOU:**) so it cannot be missed (owner request, 2026-11-07).
- End every message to the owner with a clear status: what is done or published, what is running and roughly when it finishes, and what (if anything) the owner needs to do (owner request, 2026-11-07).
- Terminal settings modeled on MobaXterm are planned in [docs/TERMINAL_SETTINGS_PLAN.md](docs/TERMINAL_SETTINGS_PLAN.md).

## Owner's non-negotiables
- Text Editor scalability (owner clarification, 2026-11-08): work effectively with text files of any size while keeping interaction and the rest of the app responsive. Fixed 16/32 MiB file and 30,000-line limits do not meet this requirement. Follow `docs/EDITOR_SCALABILITY_PLAN.md`; do not publish the current bounded-file candidate as completing it.
- Never lose credentials, vault entries, saved profiles, preferences, macros, unsaved work or active sessions. Migrate settings explicitly.
- Preserve Windows/UAC authorization, Hosts/IP/adapter review, explicit download and install consent, and checksum verification. One owner-approved exception (2026-11-11): the start that follows an update the user approved adds that same version's separate Text Editor and Terminal programs without another question (see Separate programs below).
- Never modify or overwrite previously published tags, releases or binary assets.
- Never access the owner's actual network devices, desktop or files. Use fixtures and hosted CI. One owner-approved exception (2026-12-05): the Windows jobs of checks.yml named in the repository variable `NTK_SERVER2025_JOBS` (a JSON list of job names) run on the owner's self-hosted runner (labels `self-hosted`, `windows`, `server2025`, a service under a low-privilege account), and only for push and workflow_dispatch runs of this repository; pull_request runs, and so every fork pull request, always stay on GitHub's runners. The Release workflow uses it for one job only (owner request, 2026-12-05: "Route releases there too"): `sign-package` runs there when the same variable lists `"sign-package"`, for push and workflow_dispatch runs of TechSavageWorks/network-toolkit, and otherwise on windows-latest; `windows-setup` always stays on GitHub's runners (it needs a clean machine). On that runner `sign-package` installs nothing system-wide: NSIS, the .NET SDK and the Azure CLI are the server's, the signing client goes to `RUNNER_TEMP` and the Azure sign-in to `AZURE_CONFIG_DIR` under `RUNNER_TEMP`. Keep that condition (event, repository name, variable) in every Windows job's `runs-on`, except `windows-terminal`, which always runs on GitHub's runners (it starts the native window and records real packets with netsh trace); the repository is TechSavageWorks/network-toolkit since the move on 2026-12-05. That runner keeps state between runs and has no interactive desktop, so list only jobs that need neither a clean machine nor a visible window, and clear the variable when the runner is offline (listed jobs otherwise wait for it).
- Redesign, consolidate and rename controls when owner-approved; preserve actions and data.
- Native minimum dimensions in Phase 2: main 960×600, detached Editor/Terminal 640×400.
- The old 390px Editor comparison-motion drift test and its 2px threshold are retired. Narrower widths are unsupported; use behavior/data tests and screenshot review instead of pixel-specific cosmetic gates.
- No application-code changes in Phase 1. After the UX audit, **stop for explicit approval** before implementation.
- Work in 1.18.x betas, one per approved implementation phase (2 through 6).
- Update checks must eventually run at startup and every six hours, with manual checking and explicit user approval to download/install retained.
- Keep What's New short, plain-language and focused on the experience; technical detail belongs under Additional Details. The updater shows every What's New item in full (owner request, v1.21.5), so keep the list to a few clear sentences.

## Release procedure
1. Inspect the current main branch, release notes, handoff, tags, CI and updater channel.
2. Make one reviewed beta per approved UX phase, with relevant behavior/data regressions and screenshots.
3. Record status and known limitations in concise handoff; keep technical CI evidence in an appendix.
4. Run release guards and required CI, never silence genuine security/data failures.
5. Publish via the existing guarded .github/workflows/release.yml process only after the phase is approved.
6. Verify source/tag, the executable, portable and updater ZIPs, SHA256SUMS, update-feed selection and stable-channel isolation.
7. Never replace a published release or change saved state and authorization boundaries.

## Owner approval gate
Phase 0: docs only, no release. Phase 1: audit all tools at 1280×800 and 1920×1080 in light/dark, document consolidations/settings/confirmations/discoverability, and **stop**. Implement Phases 2 to 6 only after owner approval; after Phase 6 establish docs/UI_GUIDELINES.md and freeze layout pending owner approval for later moves.

## Repository standards (all contributors and AI tools)

This repository follows the shared TechSavage1989 standard in [`docs/REPOSITORY_STANDARDS.md`](docs/REPOSITORY_STANDARDS.md), the same file in every app repository. Read it before changing anything. In short:

- **README:** centered header (real icon, one `<h1>`, tagline, quick links Download · Get started · Features · Screenshots · Updates · Development, hero image), then the standard section order. Update it in the same pull request as any user-visible change.
- **Screenshots:** real captures with fictional data in `docs/images/` (`hero.png` + kebab-case names). Recapture any screenshot a UI change makes stale, in the same pull request.
- **Layout:** compact root; respect the root allowlist and checks above. Never commit build output, binaries, archives, logs, caches or secrets.
- **Branches:** short-lived `feat/` `fix/` `docs/` `chore/` `release/` branches, one focused change per pull request, merge only on green checks, delete the branch after merging. AI sessions cannot delete branches through their GitHub access, so `.github/workflows/delete-merged-branches.yml` does it after every push to main: it deletes branches whose pull request was merged (tip unchanged) or that main already contains and are over a day old, never the default, protected or open-PR branches, and lists kept branches with unique commits in its run summary. To remove unmerged branches the owner has approved, start it from this session with `gh api -X POST repos/TechSavageWorks/network-toolkit/actions/workflows/delete-merged-branches.yml/dispatches -f ref=main -f 'inputs[branches]=<names>'` (default, protected and open-PR branches are refused; each deleted branch's last commit is logged for restore). Don't ask the owner to delete branches by hand.
- **Instructions:** this file is the single source of project rules for every tool; `CLAUDE.md` imports it. Add new rules and gotchas here.

Where this file's project-specific rules differ from the shared standard, this file wins; an enforced check script wins over both.

## Cloud agent handoffs

For Claude Code and Codex Cloud, follow the [shared handoff standard](https://github.com/TechSavageWorks/.github/blob/main/docs/CROSS_AGENT_HANDOFF.md). Record approved project scope in the issue or draft PR before editing. Push small, reviewed checkpoints during the work and before long builds; include actual test results, blockers, and the next step. Have one writer per task branch, and preserve this repository’s existing release rules. The GitHub checkpoint captures pushed work only.

## Moved topics

- [Repository layout](docs/agents/repository-layout-1.md)
- [Build and test](docs/agents/build-and-test.md)
- [Linux edition](docs/agents/linux-edition.md)

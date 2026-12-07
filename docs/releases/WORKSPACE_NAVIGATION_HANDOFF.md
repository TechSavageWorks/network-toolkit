# Toolkit workspace continuity across modes

Baseline: Stable 1.21.153 (`bc6aeac29f5be58030607321803e8fa5caff16f0`). Work is isolated from the Native file handling and screenshot releases. No version reserved.

### Cause and behavior

Classic wrote the main-window `activePage` already; Native always built Overview and never set it. Classic's startup validation also omitted Packet Capture. The setting now goes through the existing per-window settings save/close pipeline in both directions. The shared slot contains a stable tool ID; SFTP, FTP, and TFTP remain distinct in the slot even though Native renders one transfer page. Local Network and Utilities keep their existing selected subtool keys. Legacy Local routes (including the old Editor tab) and SSH Browser are normalized; an obsolete or invalid route falls back to Overview. Native doesn't return the user to the loaded route if they explicitly navigate or open a file while preferences are being read. Standalone and detached windows do not write the main-window route.

This leaves the normal save/exit transaction, the optional Close connections and tools checkbox, active-transfer guards, and credential/host-key checks unchanged. The on-disk settings still carry supported per-window choices (tool forms and chosen target, table/list filters, saved layouts and panel sizes, and transfer client/server choice); the shared editor session index still owns document order, active document and recoverable unsaved text when Restore session is enabled. The switch never saves the original editor files as a side effect.

### Restart boundaries

A mode switch still is a process restart, not a renderer swap. It does not automatically reconnect a remote console or file browser, restart a server/capture/transfer, rerun a diagnostic, or copy live console output into settings. Existing saved profiles, eligible recent connections, exported results and saved Packet Capture history remain available through their established mechanisms. The change does not invent persistence for per-run diagnostic or speed-test histories, in-flight output, menus/modals, ephemeral selection/scroll offsets, or renderer-only toggles. A deleted/invalid tool ID cannot trigger actions. The existing close safeguards decide whether to block or allow a restart.

### Validation scope

- Native: `TestWorkspaceNavigationRoundTrip` exercises the real shell/Store and synthetic loopback settings response including a persisted main route, transfer modes, Local/Utilities and late settings, and checks it doesn't issue start requests. The existing Native mode switch fixture also checks Cancel does not change active tool/subtool.
- Classic: `scripts/workspace-navigation.test.cjs` runs the production restoration code against Native-format routes, validates explicit protocol and legacy/fallback cases, and checks untouched subview/filter data. The existing browser startup and editor session fixtures exercise Cancel while a subtool is open, and test opening an Editor session on reload from the persisted route without clicking Editor. No owner machine, network, or file was used.
- Existing hosted Windows two-process test `TestInterfaceRestartWaitingChildUsesChosenRenderer`: the synthetic old process stays open while the replacement waits, production restart staging persists the requested renderer, and the child reads the same workspace through the real Native shell or the embedded Classic navigation function. It checks both directions, the active tool, and untouched subtool settings without modifying runner routing or launch policy. This is a process-wait plus renderer-state test, not a full installed two-window click-through.

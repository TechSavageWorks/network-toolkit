# Update cleanup recovery evidence

Approved for Stable 1.21.157 in #374, integrated into #375. Both interfaces expose **Show file in folder** and **Retry cleanup** beside preserved files. Four quiet retry opportunities follow healthy startup; manual retries do not restart the budget. Current application and required rollback bytes remain protected.

## Exact file reveal

Hosted Windows run [47941303247](https://github.com/TechSavageWorks/network-toolkit/actions/runs/47941303247) established that both Go and an independent C# open-and-select call could return S_OK with an unselected folder. A folder-view positive control selected the exact item, validating the observer. The final native implementation matches the parent PIDL, selects only the recorded child, and confirms the actual single selected PIDL on two observations before reporting success. Newly opened Explorer views can discard an early selection while enumeration settles. Polling is bounded; no shell script or file invocation is used.

Source `b889bb23de3abdff4992be323e0ba95493fbe407`, hosted run [47942498964](https://github.com/TechSavageWorks/network-toolkit/actions/runs/47942498964), passes the unchanged exact-selection gate for `preserved file, [1].exe`. The observer only examines its synthetic folder and verifies the original bytes remain unchanged.

## Cleanup and controls

- The same run passes real Windows locked-swap recovery, a late metadata lock after partial stage deletion, read-only cleanup, and current/rollback byte preservation before and after recovery.
- Durable receipts authorize only fixed, unchanged final stage members. Changed bytes, unknown members, links, out-of-installation paths, the running app and required rollback remain protected. Cleanup never accepts deletion paths from the UI and never recursively removes a stage.
- Retry serialization, shutdown cancellation, bounded automatic opportunities, unlisted reveal refusal and all 52 Classic updater tests pass. Native controls call the exact server endpoints and replace pending controls with the completion result.
- Integration run [47942178177](https://github.com/TechSavageWorks/network-toolkit/actions/runs/47942178177) passes the full Classic page in Windows Edge: exact file ID, one retry, disabled busy control and completion. Its reveal gate failed on the earlier `864d80ae` and was subsequently fixed by `b889bb23`; do not describe the whole earlier run as green.
- Actual Classic Edge and Native GDI recovery controls were visually reviewed in dark/light themes. Native images are in the README; all new images loaded in GitHub's rendered collapsible gallery. Fixtures use fictional data. No owner machine, network or original files were used, and the original screenshot does not identify lock versus permissions as its cause.

## Release gate

The candidate includes Terminal #371, Search #372 and the original in-app cue `10fdfe0b` from #373. The newer outbound cue stays separate with a failed strict Windows cursor-pixel gate. Keep #368 open. Require final exact push/PR `check`, `dependency-security` and `windows-browser-window`, the integrated cleanup fixture, signed Stable publication and verification of public assets/updater selection.

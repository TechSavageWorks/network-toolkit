# Editor and file manager copy-gesture cue

Tracker #368. This is separate from #370 (external Windows file drop, including OLE hover) and #372 (Search). Private reference screenshots and real files are not stored here.

## Outbound continuation (unreleased; hosted evidence pending)

The source notice now starts at Native file-row handoff and remains independently painted through Windows capture release and the nested OLE loop. It clears on every host outcome, including cancellation, failed admission and error. It does not set a cursor, create an overlay/hit target, or authorize a destination. Windows retains Copy/no-drop feedback and destination collision handling. The notice uses Classic's existing direct-copy message.

`file-drag-cues` in the existing hosted parity workflow captures both source windows while the button is held, the actual Windows cursor separately over Copy and no-drop targets, and the source after Escape. Its Classic route is the real Editor Files page with retained loopback SFTP; its Native outbound route is the real File Transfer window with loopback SFTP. These outbound routes are deliberately identified separately from the pending paired Native Editor Files physical gesture. Unit/widget evidence is not pixel evidence. Tests and captures for this checkpoint have not yet run.

## Classic reference and paired checks

- Classic WebView2: `web/assets/remote-drag.js` `begin` and `valid` accept the plain trusted file-row gesture from the live selection; `move` waits for motion, registers only metadata, and `draw` follows the cursor with a passive “Copy files · Drop into editor or folder · Esc cancels” cue. `up` and Escape remove it before dispatch and discard an unarmed registration. The row stays selected.
- Editor Files: `web/assets/file-editor.js` `beginSidebarPointerDrag`, `finishSidebarPointerDrop` and `openSidebarFileSelection` check the same source snapshot and document target. A folder is not a document. `web/assets/remote-browser.js` handles open-folder file-manager routing separately; a valid row is kept selected.
- Explorer handoff: `remote-drag.js` `handoff` transfers mouse capture to Windows only after the registered job is still valid and armed. `prepareCopy` offers a different explicit prepared copy UI and Cancel. The passive hint is not a Windows copy cursor or destination authorization.
- Native did not paint a cue between press and drop in `internal/nativeui/app/transfer_list.go`. Now the captured list paints through the UI compositor, not a hit target, so the hint follows beyond the source and does not affect transfer review. Existing file operation, stale destination, authorization and validation guards remain. Stale source refresh, escape/unexpected capture loss, pointer departure, and release clear or cancel the gesture without committing a drop; later OLE remains independent.

| Scope | Current evidence |
| --- | --- |
| Editor Files trusted row drag; follow, visible source, Escape | Classic source fixture, actual Chromium pointer with synthetic WebView host marker; pointer-following non-interactive hint and no arm/upload/download/folder mutation. |
| Native local→SFTP and SFTP→local as pointer-driven copy review | Production Native widget/dispatch and paint fixture; cue appears after motion, retains source selection and same target routing; releases before existing review. No transfer before consent. |
| Native same pane, stale source/target, modal, Escape, capture loss | Native fixture validates no transfer and clean hint lifetime. Windows host handler is scoped to captured file cues; physical capture loss not yet run. |
| Native direct outbound/Explorer handoff | Existing synthetic host/gesture checks; Native preview hides before leaving the client. Unchanged copy-only OLE. Physical in-app-to-outbound and prepared/cancel comparisons not yet rerun on this draft. |
| Named BOM-aware Editor document, folder rejection, main/standalone/detached; Terminal SFTP | Existing code paths retained; exact new paired BOM, folder and detached checks not run. Terminal SFTP uses a different Classic hint and is not in this slice. |
| Per-file collision review in external transfer | Open. Classic `transfer-drop.js:createPlan/validatePlan/execute/show` defaults collisions to Skip and permits per-item Rename/explicit Overwrite where allowed. It rejects directory overwrite and revalidates source/destination before action. Do not infer this from Native’s cue; the Native external launcher still has guarded no-overwrite-only review. A separate design/test pass must preserve atomic publication, explicit overwrite consent, stale-list checks, cancellation and no path escapes. |

## Handoff: repeat the same held gesture in both renderers

The source row stays selected. On the held press and motion, the compact accent-outlined “Copy files · Drop into editor or folder · Esc cancels” cue appears beside the pointer, follows it over the document, and clears on Escape or release without intercepting the document surface. Verify that sequence, not just successful file opening. The mounted Native Editor Files fixture drives the production list, UI capture and compositor with a document callback, in local/dark and SFTP/light cases. It records the painted hint position, hit target, selection and connection binding before and after release. It is not a physical Win32 screenshot comparison. Actual Windows Desktop/Explorer destination feedback is a separate outbound checkpoint. No owner computer, network, or original files were used.

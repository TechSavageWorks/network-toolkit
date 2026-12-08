# Native and Classic drag-and-drop: visible target audit

Tracker: [#368](https://github.com/TechSavageWorks/network-toolkit/issues/368). Baseline: signed Stable 1.21.154 (`56f1c49ce4e16d7b3aeca6da1aabc737b3286fee`). Use synthetic files, loopback SFTP/authorized fixture data and matched viewport/theme only. Do not test with the owner's machines, connections, credentials or files.

Classic is the interaction baseline. Its external editor drop handlers attach at the editor overlay, its internal file-to-document handler is narrower, and its File Transfer handlers attach to the local/remote pane (not just the table). The Classic SFTP client uses the currently opened folder when dropping on a row, not the folder under the row; preserve that behavior and provide no new implicit overwrite or move action. Native had narrower hit regions on the equivalent surfaces. Match the visible hit regions while retaining native review and cancellation. This change does not broaden the Windows drop message filter, trust raw MIME/URLs, transfer unapproved files, bypass SSH authentication or retry an ambiguous destination.

| Gesture/surface | Classic evidence | Native evidence and status |
| --- | --- | --- |
| Explorer into Editor document, rows/blank area | Overlay handlers accept external files; editor imports drafts | Native UI dispatch fixture verifies draft, CRLF, and untouched original. Real Explorer to Editor and standalone/detached matrix not run in this slice. |
| Explorer into Editor status/toolbar outside document | Trusted Chromium file drop on the rendered status area opened an imported draft (synthetic file, not Windows Explorer) | Previously rejected outside document body. Expanded Native overlay hit area; real Native UI dispatch verifies two files open as named drafts, in order. Full OS gesture into editor chrome not run. |
| Editor Files sidebar local or SFTP rows into the document | Separate document-area handlers with typed payload; folders rejected | Existing Native folder/stale-auth fixture retained; wider external acceptance does not widen the internal document-only gesture. Paired real OS/SFTP Editor gesture and export not run here. |
| Explorer to SFTP client file row, empty file pane, or path control | Trusted Chromium file drop on the rendered remote address opened review; Cancel caused no upload. Tracks valid drag via copy effect / target highlight. | UI fixture: all three surfaces route to the active folder, require approval and default to no overwrite. Existing real hosted Windows Explorer→SFTP test is directed at the path control for this change. |
| In-app Local↔SFTP client panes | Copy gesture with same open-folder semantics | Native pointer fixture: both table directions, plus local row → remote address; verifies cancel, same pane, refreshed target and modal blocking. Native Local and remote transfer still use existing guarded operation. |
| Explorer to the local pane; prepared Native SFTP export to Explorer | Existing import/review and prepared Windows outward routes | Local path receivers remain reviewed copy-only; current real outgoing hosted loopback fixture retained. Additional actual Explorer→local, row versus path, nested folder, multi-selection and explicit overwrite/cancel comparisons not run here. |
| Hover, target paint, drag cursor for OS-origin gesture | Chromium/WebView2 receives dragover/dragleave and applies valid highlights/copy drop effect | **Mismatch / open.** Native Windows uses final-only WM_DROPFILES; it cannot reproduce Classic pre-drop repaint on this route. Keep native integrity and copying restrictions when designing a scoped OLE IDropTarget follow-up. Internal gesture visual feedback also needs paired review. |
| FTP/FTPS/TFTP and server/shared file managers | Classic refuses external Explorer→FTP/FTPS for lack of atomic collision guarantees. | Native now also refuses this gesture while preserving explicit FTP transfer controls; targeted rendered Native fixture passes. Do not infer other protocol behavior from SFTP. Audit row/blank/address/hover, permissions and transfer types separately. |
| Disconnected pane, stale connection, modal, cancel, original protection | Protocol and engine review conditions | Native targeted tests include stale folder/connection, cancel, overlapping modal, source guard and no silent overwrite. No runtime policy changes. |

## Additional observed review mismatch

Classic shows per-item collision choices (Skip, Rename, and explicit Overwrite where supported). Native's simple Explorer review is no-overwrite only; it does not offer the same review controls. This change keeps the safe native fallback instead of introducing overwrite through broader hit regions. Native tabs/sidebar and server-side file manager have their own additional routes; don't infer their behavior from this client patch.

## Other tool parity audit categories for #368

| Group | Compare on matched supported light/dark Windows viewports | Status in this change |
| --- | --- | --- |
| Terminal | Pane layout, viewport and copy hints, selection, keyboard, disconnected controls, reconnect, session/tab moves, SFTP | Separate work; not verified here. |
| Text Editor | File/tab operations, editing/undo/save, read-only and large files, folders/compare, menus and shortcuts, workspace restore, main/standalone/detached | Drop-surface coverage only; all other interactions not run. |
| Transfers | Client/server views by protocol, path/nav, same/other-pane gestures, actual Explorer, copy/move/overwrite, queue/cancel, progress/errors, saved-auth boundaries | SFTP pane zone checks only; not blanket parity. |
| Diagnostics, Discovery, graphs and reports | Inputs, tooltips, status/navigation, hover/selection, data and filters, panes, exports and accessibility | Not run. |
| Local Network, Utilities, Capture and Speed Test | Inputs/subtabs, permissions, empty/error/loading states, layouts, actions, logs/history when supported | Not run. |
| App shell, settings, updater and secondary windows | Focus/keys, menus, restart paths, saved preferences, consent boundaries, rendering at supported sizes | Not run beyond unchanged guard fixtures. |

Use a separate evidence row for visual feedback versus completed transfer. A passing byte-copy mock is not a passing desktop gesture, and a working address bar in one mode is not evidence for folders, multi-select, all protocol modes, or another window type.

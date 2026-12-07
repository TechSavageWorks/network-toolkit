# Native / Classic file transfer parity
Classic is the reference implementation. For each operation verify the output bytes, source and destination, selection, cancel/reconnect behavior and meaningful errors rather than only verifying that a button exists. Do not use real devices, saved credentials, or the owner's workstation.

| Surface | In this checkpoint | Still needs proof or work |
| --- | --- | --- |
| Terminal SFTP sidebar, writable session | Native now receives an Explorer file drop and confirms the destination; uses the existing engine upload with the same session ID and ownership revision. Shared with the existing From Windows chooser. | Real Windows drag and file-byte proof; manual path upload and file/folder download with fixtures; remote-to-local pane routing; accurate progress and errors; the read-only detached cases. Terminal throws a clear error on a dropped folder and points to File Transfer. |
| Two-pane File Transfer SFTP and FTP/FTPS clients | Incoming files/folders in the remote file list call the existing confirmed upload queue, with destination changes rejected before confirmation. | Real file and folder upload/download, hosted Windows pane-to-pane and Explorer drag-out/cancel, multi-select, chosen paths, conflicts and reconnect/error paths. Folders use the existing bounded tree-copy code. |
| File Transfer server/local shared folder, TFTP, and editor-embedded browser | No change claimed. | Compare exactly which drag sources and targets Classic exposes. Verify Add files, shared-folder drops and conflict choices, copy out, TFTP get/put, and editor remote open/save. |
| Standalone/detached windows | Existing Windows host routes drops only into a visible target. The Terminal upload drop rejects detached views and does not widen the Windows message filter. | Verify Classic ownership and read-only controls plus safe drag-out from detached. |
| Terminal interactions and wider app | Tracked separately; no release, settings, transport or credential changes from this checkpoint. | Check both modes in light/dark and normal/split/detached layouts; cover terminal gestures, navigation and settings, Editor, file transfer, remaining utility workflows, and error states before calling parity complete. |

The host accepts only an OS file-drop event in the client area and dispatches by actual hit-test, including modal isolation. This adds the previously absent ingress path; it does not establish that every reported transfer failure has the same cause.

Windows test `TestWindowReceivesExplorerFormatFileDrop` sends a test-owned Explorer-format `DROPFILES` handle to the actual window and checks nonclient rejection, zoomed coordinates, Unicode paths and local fixture bytes. It does not drive Explorer itself, upload bytes to a file server, or prove transfer parity.

The synthetic UI now rejects cancelled drops and confirmations after a local/remote refresh or a connection change. Independent SFTP wire fixtures check exact binary download bytes, uploaded payload bytes, and preservation of an occupied local path. These are not a combined end-to-end Windows/remote transfer test.

Native now also accepts a drag across the two client file lists, in either direction. It uses the standard confirmation and copy queue, and rejects stale folders, covered targets and cancelled gestures. Synthetic UI tests drive mouse events through dispatch and check exact source, destination and no overwrite. This does not itself establish real-Windows or byte-level parity.

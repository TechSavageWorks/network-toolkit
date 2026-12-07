# Native file gesture parity

Compare Classic's working Editor and Windows file browser with an isolated Native fixture.

| Gesture | Native path |
| --- | --- |
| Explorer → Editor | Win32 file-drop event opens a named draft using the engine's bounded streaming decoder. Original is not bound or overwritten. |
| Editor Files → document area | The existing pointer gesture opens visible local files or files from the still-authorized SFTP connection. It does not compete with Windows out-drag or bypass detached approval. |
| Explorer → local file-browser pane | Validate selected files/folders, show the destination review, copy only with the current folder confirmed, and never silently replace an existing item. |
| Local ↔ remote browser panes | Keep the existing copy-only drop, review, and queued transfer in each direction. |
| Copy/Paste in file browser | Snapshot selection, destination and source connection. Reject stale remote files before either direction. |
| Files → Windows Explorer | Keep direct copy-only drag; right-click Copy to Windows Explorer adds Classic's optional prepared copy with a drag handle and Cancel. |
| Terminal SFTP | Existing approved copy, paste, Explorer in/out, read-only detached behavior, and connection ownership stay in place. |

Explorer draft saving behaves like Classic: use Save copy, or choose a path explicitly from Save As. No integrity-level filter changes. No owner files or devices used.

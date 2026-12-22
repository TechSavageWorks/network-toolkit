# File Transfers

Open **File Transfer** in the Transfer group. The buttons at the top choose the protocol: SFTP, FTP / FTPS or TFTP. Each protocol's tooltip states its security. File Transfer reopens the protocol you used last, and each protocol keeps its own settings, saved connections and Server/Client mode. Command search (Ctrl+Shift+P) also finds SFTP, FTP / FTPS and TFTP by name.

The connection sidebar (Client) and the server settings sidebar (Server) can be resized, hidden or moved to the other side with ⇄ at the bottom of their icon strip; each protocol keeps its own choice.

In the Native Windows SFTP and FTP/FTPS clients, drop files or folders from Explorer onto the remote file list, or drag a selection between the local and remote lists. Confirm the destination to copy. The writable Terminal SFTP sidebar accepts regular files. Use the full File Transfer client to upload a folder.

In Server mode, drop regular files onto **Shared files** or choose **Add files**. Review the destination names, choose Skip or Overwrite for conflicts, then select **Copy files**. Rename a file in the review to keep both copies. Use **Add by local path** for folders or files over 512 MiB.

## Choose a protocol
- **SFTP:** SSH-based file browsing and transfers. It may reuse an already connected and authenticated terminal session where the remote device supports the SFTP subsystem.
- **FTP/FTPS:** file transfer using FTP, with TLS when FTPS is selected and supported.
- **TFTP:** lightweight file transfer where appropriate; be aware it does not provide SSH-style authentication or encryption.

## Before transferring
Direct SFTP connections using **Password** authentication can reuse the supplied or saved login password for the first standard hidden password-only SSH challenge. The password is supplied automatically at most once during that connection attempt. If the server needs MFA, a password change or another manual answer, connect through Terminal and use that authenticated session for SFTP. Verify the SSH host fingerprint before connecting.

SSH sign-in notices that ask for no answer continue automatically by default for new SFTP connections and SSH profiles without a saved choice. A saved off choice is preserved. To change that choice, edit **Automatically continue through SSH notices** in the Terminal profile, connect that profile, then use its authenticated session for SFTP. Questions requiring a password, verification code or another answer keep their normal authentication flow. See [SSH sign-in notices](terminal.md#ssh-sign-in-notices).

Review the remote host, protocol, local and remote paths, overwrite confirmation and permissions. Do not assume files are safe to replace without checking their destination and the consequence of overwriting.

Use the visible **Reset panes** action in the two-pane browser to restore the default layout. The divider can also be reset by double-clicking.

If a saved SSH credential asks for a fingerprint, [check the device key](terminal.md#save-a-password-before-you-connect) before approving it. If FTP or SFTP reports that a listing is too large, open a smaller subfolder directly. The browser limits each listing to 10,000 entries and 8 MiB of response data. Long names or lines can reach a limit sooner.

## During a transfer
Monitor progress and cancellations. Closing a borrowed SFTP operation should not terminate the interactive SSH terminal. Preserve open sessions and avoid writing incomplete data over valid files.

## When the server is busy

Each listener accepts up to 16 active requests, including up to eight from one address. TFTP allows up to four uploads at a time. Wait for a transfer to finish before retrying. FTP file operations stay inside the folder selected for sharing.

Previewing, editing or dragging a remote file can require a temporary local copy. If the app reports a size or free-space limit, check the available storage and download the file directly to a folder with enough room.

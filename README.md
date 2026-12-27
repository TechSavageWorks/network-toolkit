<p align="center">
  <img src="docs/images/logo.png" width="112" alt="Network Toolkit logo: a terminal window joined to a network diagram, with two arrows, on a dark blue tile">
</p>

<h1 align="center">Network Toolkit</h1>

<p align="center"><b>Network diagnostics, device connections, file transfers and network administration in one app, for Windows and (in beta) Linux.</b></p>

<p align="center">
  <a href="https://github.com/TechSavageWorks/network-toolkit/releases/latest"><img src="https://img.shields.io/github/v/release/TechSavageWorks/network-toolkit?label=latest&color=1765c5" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/Windows-10%20%2F%20Server%202016%2B%20x64-0b1f43" alt="Windows 10 or Windows Server 2016 and later, x64">
  <img src="https://img.shields.io/badge/Linux-beta-0b1f43" alt="Linux beta">
  <img src="https://img.shields.io/badge/built%20with-Go-08b9f2" alt="Built with Go">
</p>

<p align="center">
  <a href="#download">Download</a> · <a href="#getting-started">Get started</a> · <a href="#features">Features</a> · <a href="#screenshots">Screenshots</a> · <a href="#updates-and-settings">Updates</a> · <a href="#development">Development</a>
</p>

<p align="center">
  <img src="docs/images/hero.png" width="900" alt="Test a target showing a completed Ping with response-time graph, statistics and samples">
</p>

## Features

Network Toolkit is for network and systems administrators who want their everyday checks, terminals, transfers and config editing in one place.

<table>
  <tr>
    <td width="33%" valign="top"><h3>🩺 Diagnose</h3>Ping, trace route, DNS, TCP ports, website, TLS and SMTP checks, discovery and a speed test, from one page per target.</td>
    <td width="33%" valign="top"><h3>📦 Packet capture</h3>Record while a problem happens and get a plain answer, with the packet list and PCAPNG export for experts.</td>
    <td width="33%" valign="top"><h3>🖥️ Terminal</h3>SSH, Telnet and serial sessions in tabs, with saved connections, macros and highlighting.</td>
  </tr>
  <tr>
    <td valign="top"><h3>📁 File Transfer</h3>Browse, transfer and host files over SFTP, FTP/FTPS and TFTP.</td>
    <td valign="top"><h3>📝 Text Editor</h3>Open, edit and compare files of any size, including network device configurations.</td>
    <td valign="top"><h3>🔒 Safe by design</h3>An encrypted password manager, reviewed configuration changes and verified updates you approve.</td>
  </tr>
</table>

### Diagnose

- **Troubleshoot (Windows):** one button checks the adapter, address, router, Internet, DNS, web access and connection quality, then names the likely cause and what to try. Enter a site, server or device to find out why that one does not work. It changes nothing. See the [diagnostics guide](docs/guide/diagnostics.md#troubleshoot-a-connection).
- **Test a target:** enter a host once and run a device check, Ping, Trace route, DNS lookup, TCP port checks, a continuous monitor or device details from one page. Drag the tabs into your preferred order.
- **Test a website:** HTTP and TLS certificate checks for one address; SMTP tests for mail servers.
- **Discover network devices** and inspect connection details.
- **Watch targets** with live response-time graphs.
- **Copy and export results on Windows:** copy a row, a full filtered column or the filtered list. Main Copy and TXT exports use padded columns and a header divider. Choose rows and columns for clipboard, CSV, Word, PDF or an interactive HTML report that works offline. See [Copy and export results](docs/guide/diagnostics.md#copy-and-export-results).
- **Packet capture for everyone:** record while a problem happens, then get a plain answer ("2 problems found") with what each problem means and what to check next. Check a website or device step by step to see where its connection stopped. Experts keep the packet list, filters, technical details and PCAPNG export.
- **Speed test:** measure download, upload, latency and jitter to the Internet (through Cloudflare's speed test service) or between two computers on your network that both run Network Toolkit, including latency while the link is busy. See the [diagnostics guide](docs/guide/diagnostics.md#speed-test).

### Connect and transfer

- **Terminal:** connect with SSH, Telnet and supported serial terminals, using saved connections, multiple tabs and macros. Macros run ordered command lists, including multiline Command + Enter steps. Customize the terminal context menu to keep the actions you use. The console bar shows which controls need an open session.
- **Password manager:** save usernames with passwords or SSH keys in an encrypted vault, with or without a master password; a strength gauge helps you choose one. Save a device's password before you ever connect to it; its SSH host key is checked on the first connection, and a saved password can also answer a Telnet device's login prompts. Each approval prompt can be turned off in Password manager.
- **File Transfer:** browse, transfer and host files over SFTP, FTP/FTPS and TFTP from one page. In the Native Windows client, drag Explorer items onto the remote file list or drag between the local and remote lists. Review the destination before copying.

<details>
<summary><b>More about the Terminal</b></summary>

- The Windows terminal highlights the row under the pointer. Click a highlighted address, interface or status value to copy it. A “Click to copy” hint appears beside the pointer over a copyable value, with a themed confirmation in the pane after copying.
- Terminal tabs show a recognized device name above its address. Names you set in Saved or Recent take priority. The name follows the session across reconnects and separate windows.
- When a session disconnects, the **Start a terminal** screen lets you **Reconnect** or press **R**. Choose **View output** to see the previous console output.
- Switch prompts use the full terminal area from the moment you connect or reconnect, including in split panes.
- The SFTP tab appears for recognized file servers or devices that have successfully offered SFTP. Use Browse SFTP to check an unknown SSH device when needed; connecting never starts that check automatically.
- When a saved SSH credential has no approved host key, [check the fingerprint](docs/guide/terminal.md#save-a-password-before-you-connect) with the device administrator before approving the first connection.
- Password authentication can reuse a saved password for a standard SSH login-password challenge, including ESXi; MFA and password changes still ask you.
- SSH connections automatically continue through server notices that request no answer by default; you can turn this off in the connection settings, and saved off choices are kept.
- With the Windows setup, make the Terminal your default app for `ssh://`, `telnet://` and `serial:` links; each link opens a filled-in connection form for you to confirm.
- Color terminal output with universal highlighting (devices, servers and logs) or MobaXterm-style keyword rule sets, each with its own colors, including your own `.msyn` files. Universal separates command heads, options, modes and numbers, including spanning-tree and PoE configuration. Pick a color (or none) for the device's name in its prompt, and choose the font size, cursor, color scheme, scrollback, bell and line-ending options.
- Risky pastes are flagged before they are sent. Review multiline input from the terminal or command bar and choose raw paste or one line at a time, including at standard VMware ESXi shell prompts; a blocked send explains why.

See the [Terminal guide](docs/guide/terminal.md).
</details>

### Edit and administer

- **Text Editor:** open, edit and compare text files, including FortiOS and other network device configurations with syntax coloring. It opens any file, whatever its name: encoding and line endings are kept as they are, and a file that is not text is shown read-only. It processes large files in the background without fixed file-size or line-count limits.
- **Local network:** view local network information and review authorized configuration changes.
- **Network utilities:** Wake on LAN, an IPv4 subnet calculator, a transfer-time estimate and a MAC address formatter.

<details>
<summary><b>More about the Text Editor</b></summary>

- **Windows defaults:** with the Windows setup you can make it your default app for text, configuration, script and source files, or pick it under **Open with** for any other file. You can also make it **replace Windows Notepad** system-wide (the way the Notepad Replacer app does, with administrator approval and a one-click undo), or just set it as the Windows default for text files from **App settings → Editor**.
- **Picks up where you left off:** like Notepad, it reopens the files and unsaved changes you had open last time.
- **Text size and drag-out:** hold Ctrl and roll the mouse wheel over the text to change its size. Drag a tab's file icon out of the window to save a copy of it on the desktop or in a folder, or to upload it on a web page.
- **File row copy cue:** while dragging a Files row inside the Windows app, a compact hint follows the pointer and clears on Escape or release.
- In a narrow Text Editor window, Docs, Connect and Files open over the document. Widen the window to restore your sidebar layout.
- **Document Map and Document List:** like Notepad++, a **Document Map** at the right edge shows the whole document and the part on screen (drag its edge to widen it; wide enough, a short document shows its text), and the **Document List** in the sidebar lists the open documents. **More** → **View** chooses which of the sidebar's Docs, Connect and Files buttons it shows, or none for the full width.
- **Keep a separate copy:** in the Text Editor choose **More → Save copy** to export the current text without changing the open tab or clearing its unsaved edits.
- **Tools menu:** splits lines at a text such as `&`, joins, sorts and de-duplicates lines, decodes and encodes Base64, URL, hex and HTML text and formats JSON and XML, on files of any size. Each tool explains itself with a tiny example, and Base64 decode can decode the part before a few extra characters at the end, so a one-line encoded settings file becomes readable in three steps (see the [Text Editor guide](docs/guide/editor.md#make-a-one-line-encoded-settings-file-readable)).
- **Find window:** a Notepad++-style window (Ctrl+F, Ctrl+H, Ctrl+M) finds, counts, replaces and marks text with Normal, Extended (`\n`, `\t`) and regular expression modes, in the selection, the document or all open documents. **Find All** lists every match in a Search results panel at the bottom of the editor, even millions of them, and bookmarks (Ctrl+F2, F2) mark lines to come back to.
- Detached Text Editor windows keep their own sidebar layout. Changing the panel, width or dock in one leaves the main editor layout in place.
- Choose **More > Text colors** to adjust the editor background, normal text and syntax colors.
- **Works with the Terminal:** send selected commands to a Terminal session and bring terminal output back into a document. In a detached SFTP workspace, Edit opens the selected file in the main Text Editor on the same SSH connection.
- **Move between editor windows:** detach documents into a connected window, or hand eligible local files and drafts to an already open standalone Text Editor. Unsaved text and supported undo history are kept, and the original tab remains if the destination cannot confirm it.
- Compare two open documents by their tab names and paths, including files with the same name in different folders.
- **Compare:** marks moved blocks, uses gray spacers to keep matching lines aligned, and can highlight the changed portions of paired lines. It keeps FortiOS policies with matching IDs and UUIDs aligned across inserted blocks.
- Related right-click commands are grouped in submenus, and Word Wrap works in large files.

See the [Text Editor guide](docs/guide/editor.md).
</details>

### App and settings

- **Window placement:** native windows remember their size, position and maximized state across restarts and updates, including separate Terminal and Text Editor windows.
- **Customizable Overview:** choose which dashboard sections to show, and drag them into the order you want; the layout is kept between runs.
- **One set of settings and saved data:** the portable program, the installed program, the Terminal window and the Text Editor window share saved connections, saved credentials, trusted SSH keys, macros and settings. Change something in one and it shows in the others.
- **Settings and updates:** save preferences and use the built-in updater.
- **App controls and copying:** interface labels, buttons and tabs do not create text selections. Text fields, documents, terminal output and result values keep their selection and Copy actions. Right-click uses Network Toolkit menus, and profile and file questions appear in the app.

## Screenshots

Expand a screenshot title to view the image here. All captures use fictional example data.

<details>
<summary><b>Copy filtered results by column or row</b></summary>

<img src="docs/images/results-copy-light.png" alt="Windows Network discovery with an address filter, column copy icons, row Copy buttons and independent selection checkboxes in the light theme" width="900">
<img src="docs/images/results-copy-dark.png" alt="The same filtered discovery results and copy controls in the dark theme" width="900">

Copy includes every matching page. The row checkboxes choose results for a selective export.

</details>

<details>
<summary><b>Choose results and columns for a formatted export</b></summary>

<img src="docs/images/results-export-light.png" alt="Export results dialog with Filtered results, Interactive HTML, column checkboxes, Choose rows, Copy and Export in the light theme" width="900">
<img src="docs/images/results-export-dark.png" alt="The same result scope, format and column controls in the dark theme" width="900">

The dialog shows the included row and column counts before copying or saving. HTML reports support offline search, sorting, column controls and printing.

</details>

<details>
<summary><b>Copy cue while dragging an Editor file row</b></summary>

<img src="docs/images/native-editor-copy-cue.png" alt="Native Editor Files row held over the document with the pointer-following Copy files cue visible" width="900">

</details>

<details>
<summary><b>Recover preserved update files</b></summary>

<img src="docs/images/update-cleanup-dark.png" alt="Native Updates settings with Retry cleanup and Show file in folder controls in the dark theme" width="900">
<img src="docs/images/update-cleanup-light.png" alt="The same update cleanup recovery controls in the light theme" width="900">

</details>

<details>
<summary><b>Packet capture explained in plain words</b></summary>

<img src="docs/images/packet-capture.png" alt="Packet capture result saying 2 problems found, a step-by-step check showing that Remote Desktop on 192.0.2.12 refused the connection, and plain explanations of a missing DNS name and the refused connection" width="900">

</details>

<details>
<summary><b>SSH and serial tabs with readable switch configurations</b></summary>

<img src="docs/images/terminal.png" alt="Terminal with three session tabs showing switch configuration commands, options and values in distinct colors, and a sidebar of saved connections" width="900">

</details>

<details>
<summary><b>Compare two device configurations with a change map</b></summary>

<img src="docs/images/text-editor-compare.png" alt="Text Editor comparing two switch configurations side by side with added lines highlighted and a change map" width="900">

</details>

<details>
<summary><b>SFTP client with local and remote files (light theme)</b></summary>

<img src="docs/images/file-transfer.png" alt="File Transfer connected to an SFTP server, with local and remote file lists and transfer activity" width="900">

</details>

### Test a target

<details>
<summary><b>Trace route with hop hostnames and probe times</b></summary>

<img src="docs/images/trace-route.png" alt="Trace route results listing eight hops with hostnames, round-trip times and one hop without a reply" width="900">

</details>

<details>
<summary><b>DNS lookup across common record types</b></summary>

<img src="docs/images/dns-lookup.png" alt="DNS lookup results with A, AAAA, CAA, MX and NS records and their TTLs" width="900">

</details>

<details>
<summary><b>TCP port checks: open, refused and timed out</b></summary>

<img src="docs/images/tcp-ports.png" alt="TCP ports results showing open, closed and timed-out ports with connect times" width="900">

</details>

<details>
<summary><b>Connection monitor with a ten-minute response-time graph</b></summary>

<img src="docs/images/connection-monitor.png" alt="Connection monitor graph of 600 TCP connection samples with loss and timing statistics" width="900">

</details>

### Test a website and mail server

<details>
<summary><b>HTTP check with redirects, TLS and timing (light theme)</b></summary>

<img src="docs/images/website-http.png" alt="HTTP check results with status 200, total time, TLS details and a redirect from HTTP to HTTPS" width="900">

</details>

<details>
<summary><b>TLS certificate validation and chain</b></summary>

<img src="docs/images/website-tls.png" alt="TLS certificate results showing a passed validation, TLS 1.3 and the certificate chain" width="900">

</details>

<details>
<summary><b>SMTP test from connection to test message</b></summary>

<img src="docs/images/smtp-test.png" alt="SMTP test results listing each stage, including STARTTLS and authentication, as passed" width="900">

</details>

<details>
<summary><b>Network discovery with hostnames, vendors and open ports</b></summary>

<img src="docs/images/network-discovery.png" alt="Network discovery of a /25 network listing responding devices with MAC addresses, vendors and open TCP ports" width="900">

</details>

### Local network, utilities and settings

<details>
<summary><b>IP configuration with public IP and IPv4 settings</b></summary>

<img src="docs/images/local-network.png" alt="Local network IP configuration showing the current adapter settings and an IPv4 settings editor" width="900">

</details>

<details>
<summary><b>Review hosts file changes before saving</b></summary>

<img src="docs/images/hosts-file-review.png" alt="Review hosts file changes dialog showing one changed line before saving" width="900">

</details>

<details>
<summary><b>IPv4 subnet calculator (light theme)</b></summary>

<img src="docs/images/network-utilities.png" alt="IPv4 subnet calculator showing network, broadcast, usable range and masks for a /26" width="900">

</details>

<details>
<summary><b>Update checks in App settings</b></summary>

<img src="docs/images/settings-updates.png" alt="App settings Updates section with automatic and beta update options and the latest stable release" width="900">

</details>

## Download

<p>
  <a href="https://github.com/TechSavageWorks/network-toolkit/releases/latest"><b>⬇️ Get the latest release</b></a> · <a href="https://github.com/TechSavageWorks/network-toolkit/releases">All releases</a>
</p>

| File | What it is |
| --- | --- |
| `Network_Toolkit_<version>_Windows_x64_Setup.exe` | Windows installer. Choose an install folder, an optional desktop shortcut and an optional **Edit with Network Toolkit Text Editor** Explorer right-click entry. Adds Start menu shortcuts for Toolkit, Text Editor and Terminal. |
| `Network_Toolkit_<version>_Portable.zip` | Portable package: `Network_Toolkit.exe` plus the separate `Network_Toolkit_TextEditor.exe` and `Network_Toolkit_Terminal.exe`. Extract it anywhere and run it. |
| `Network_Toolkit.exe` | The main portable program on its own. |
| `Network_Toolkit_<version>_Update.zip` | The package the in-app updater downloads; you don't need it yourself. |
| `Network_Toolkit_<version>_Linux_x86_64.tar.gz` | Linux beta for 64-bit x86. |
| `Network_Toolkit_<version>_Linux_aarch64.tar.gz` | Linux beta for 64-bit Arm. |
| `SHA256SUMS` | Hashes for checking every file above. |

Betas are published on the [releases page](https://github.com/TechSavageWorks/network-toolkit/releases) and offered in the app only after you opt in to the beta channel.

<details>
<summary><b>Separate Text Editor and Terminal programs, and the portable copy</b></summary>

The Text Editor and the Terminal are also separate programs, **`Network_Toolkit_TextEditor.exe`** and **`Network_Toolkit_Terminal.exe`**, beside `Network_Toolkit.exe` in the portable package and in the installed folder, each with its own icon and name in the taskbar and Task Manager. They share all settings and saved data with the main program, the Text Editor and Terminal apps can send text to each other, and updates install the three together. See [Windows installation and defaults](docs/guide/settings-and-updates.md#windows-installation-and-defaults).

Started from the portable package, Network Toolkit can do the same as Setup from **App settings**: **Editor → Use this copy's Text Editor in Windows** offers the portable copy's Text Editor in Windows' **Open with** and **Default apps** (with an optional right-click entry), and **Updates → Install the full version** downloads Setup for the same version, checks it against **`SHA256SUMS`** and starts it when you confirm. Both keep your data folder and settings. See [Portable copy: Text Editor in Windows](docs/guide/editor.md#portable-copy-use-its-text-editor-in-windows) and [Install the full version](docs/guide/settings-and-updates.md#install-the-full-version-from-the-portable-copy).

**Linux (beta):** the Linux edition is an opt-in beta while it gains every Windows feature ([plan](docs/LINUX_PLAN.md)).
</details>

## Requirements

- Windows 10 or Windows Server 2016 or later, x64, for setup and the portable application. Older Windows (Server 2012 and 2012 R2) cannot run it.
- On Windows the app draws its own window directly with Windows. It needs neither the WebView2 Runtime nor a browser, so it opens the same way on Windows Server.
- Linux beta: a 64-bit x86 or Arm Linux desktop (Ubuntu, Debian, Mint, Fedora, Arch and similar). Google Chrome, Chromium, Microsoft Edge, Brave or Vivaldi gives the app its own window; otherwise it opens in your default browser.
- Network access and permissions appropriate to the tools being used.
- Windows administrative approval for protected system changes, when requested.
- Compatible remote services, such as an SSH server with SFTP enabled, for connection-dependent features.

## Getting started

1. Download the stable portable package and extract it to a location you control (or run Setup).
2. Start **Network_Toolkit.exe**, or **Network_Toolkit_TextEditor.exe** or **Network_Toolkit_Terminal.exe** for the Text Editor or the Terminal alone.
3. Select a tool from the navigation menu.
4. Enter a target or create a terminal connection, then run only the operations you are authorized to perform.
5. Review any changes to network configuration before confirming them.

On Linux (beta), extract the `.tar.gz` and run **`./network-toolkit`** from its folder. Enter the [one-time window code](docs/guide/settings-and-updates.md#open-the-linux-app) in the window Network Toolkit opens. Choose **App settings → Add to applications menu** to start it from your desktop's menu next time. Some Windows features arrive on Linux in later betas; the [Linux plan](docs/LINUX_PLAN.md) lists what is ready.

## How to use

- **Run a check:** pick **Test a target**, enter a host and choose Ping, Trace route, DNS, Ports, Device check or Details.
- **Copy or share results on Windows:** apply your filters, then use a column or row Copy action, or the main Copy button for all matching rows. Choose **Export results** to select filtered, selected or all rows, choose columns, and save TXT, CSV, Word, PDF or interactive HTML. View plain-text tables in a fixed-width font such as Consolas. The [copy and export guide](docs/guide/diagnostics.md#copy-and-export-results) explains the options.
- **Connect to a device:** open **Terminal**, fill in the connection form or pick a saved connection; save its password in **Password manager** first if you like.
- **Move files:** open **File Transfer** and choose SFTP, FTP/FTPS or TFTP.
- **Edit or compare a configuration:** open **Text Editor**, open the files and use **Compare**.

| Keys | What they do |
| --- | --- |
| F1 / Ctrl+Shift+P | Open Help or search commands outside a focused terminal, including while a status notice is visible. A focused terminal sends F1 and Ctrl+Shift+P to the device unless a terminal binding handles them. |
| Ctrl+F / Ctrl+H / Ctrl+M | Text Editor: open the Find window on Find, Replace or Mark |
| F3 / Shift+F3 | Text Editor: find next / previous |
| Ctrl+F2 | Text Editor: bookmark the line (again to remove it) |
| F2 / Shift+F2 | Text Editor: go to the next / previous bookmark |
| Ctrl+mouse wheel | Change the text size in the Text Editor or a terminal |

The topic guides explain each area of the app:

- [Getting started with diagnostics](docs/guide/diagnostics.md)
- [Terminal](docs/guide/terminal.md)
- [Text Editor](docs/guide/editor.md)
- [File transfers](docs/guide/transfers.md)
- [Network configuration](docs/guide/network-config.md)
- [Settings and updates](docs/guide/settings-and-updates.md)
- [Tool workflows](docs/guide/workflows.md) and [graph controls](docs/guide/graph-controls.md)

### Responsible use

Use scanning, configuration, capture and connection features only on networks and systems you own or are authorized to administer. Protected system changes require review and Windows approval. Keep credentials private and check the destination before transferring or overwriting files.

## Updates and settings

If update cleanup is pending, **Show file in folder** selects the preserved file and **Retry cleanup** tries again. Automatic retries are limited; the current app and rollback copy are kept.

Use **Check for updates** to check manually; automatic checks run while enabled. Beta updates are available only after opting in to the beta channel. Downloading and installing an update requires explicit approval, and packages are verified against `SHA256SUMS` before installation. Your saved profiles, settings and credential vault are kept. An update does not run Setup: if an older Setup offered the Text Editor for only some file types, **App settings → Updates** offers to run this version's Setup once ([details](docs/guide/settings-and-updates.md#updates)).

Open **App settings** to search General, Appearance, Terminal, Editor, Graphs, Transfers, Network, Updates and Confirmations. Settings search includes available choices, such as 24-hour time. Command search opens the Hosts file editor or a specific file transfer protocol. On small or low-resolution displays the window scales down automatically; choose your own **Interface size** (50% to 250%) under **App settings → General**. Diagnostic results stay in the current session until you export them. See the [change history](CHANGELOG.md) for what each release changed.

| What | Where |
| --- | --- |
| Settings, saved targets, connections, credentials and macros (Windows) | `%LocalAppData%\NetworkToolkit`, or the folder chosen under **App settings → General → App data location** |
| Settings and saved data (Linux beta) | `~/.config/NetworkToolkit` |
| A Setup downloaded by **Install the full version** | `%LOCALAPPDATA%\NetworkToolkit-Setup` |

Preferences, saved targets and connection profiles are shared by Network Toolkit, its Terminal window and its Text Editor window ([details](docs/guide/settings-and-updates.md#one-set-of-settings-and-saved-data-for-all-apps)).

## Troubleshooting

- **It won't start on Windows Server 2012 or 2012 R2:** those versions can't run it; use Windows 10 or Windows Server 2016 or later.
- **The Text Editor is offered for only some file types after an update:** open **App settings → Updates** and run this version's Setup once when offered.
- **Packet capture questions:** see [packet troubleshooting](docs/PACKET_TROUBLESHOOTING.txt) and [packet capture privileges](docs/PACKET_CAPTURE_PRIVILEGES.md).

## Development

Read [AGENTS.md](AGENTS.md) and the [development handoff](docs/DEVELOPMENT_HANDOFF.md) before changing anything; the shared organization standard is in [docs/REPOSITORY_STANDARDS.md](docs/REPOSITORY_STANDARDS.md). Use the scripts and vendored dependencies already in the repository. The distributed Windows executable keeps the filename **Network_Toolkit.exe**.

```sh
go test -mod=vendor ./...
node --test scripts/*.test.cjs
python3 -m unittest discover -s scripts -p '*_test.py'
python3 scripts/github_release.py validate
sh ./build.sh
```

`sh build.sh` (or `BUILD_WINDOWS.cmd`) produces `build/Network_Toolkit.exe` and the separate Text Editor and Terminal programs. README screenshots are regenerated with `node scripts/readme-screenshots.browser.cjs` (synthetic data only). See the [development instructions](docs/DEVELOPMENT.md) for the full build and test commands and the [UX development plan](docs/UX_POLISH_PLAN.md) for planned work.

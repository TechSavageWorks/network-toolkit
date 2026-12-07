# Native / Classic interaction parity

Baseline: `v1.21.134`; compare the Native front end with Classic on the same source, settings, theme, window size, and fixture. Classic is the behavioral reference. Do not use real devices or credentials. Do not treat a matching screenshot as proof an interaction works.

| Surface | Classic reference | Native finding at baseline |
| --- | --- | --- |
| Terminal hover and highlighted-value copy | `terminal-copy.js`, `terminal-copy.css`, `terminal-highlight.js` | Missing row hover and primary-click copy. The settings checkbox exists but that gesture is not wired. Copy only marked IP/CIDR, MAC, interface and status values; preserve mouse-controlled remote apps, normal selection, and local-only clipboard writes. |
| Terminal context menu | `terminal-interaction.js` | Native has a short fixed menu. Missing line and highlighted-value commands. Audit the remaining actions, settings-based visibility/order, and per-pane targeting; presence in a toolbar does not count as menu parity. |
| Terminal keyboard, split/detached windows, alternate screen and wrapping | Classic scripts and fixtures | Not yet verified end to end. Include scrollback, zoom, light/dark, selection, clipboard, focus, and existing keyboard shortcuts. |
| Main pages, menus, dialogs and settings | Classic browser parity fixtures | Existing render tests and separate PR #314 cover selected pages and layout details only. Audit navigation, keyboard access, action/state transitions, persistence and error paths independently. |
| Editor, file transfer and remaining tools | Classic front end and existing browser workflows | Unverified in this audit. Compare create/open/save, selection, text/navigation shortcuts, drag/drop, live and unavailable states using fixtures. |

A row is complete only when the equivalent controls, state transitions and input gestures are exercised and verified in both modes. Capture unresolved differences explicitly. No parity or release claim based solely on unit tests or a single view.


## Main tools, navigation and settings review

Compare navigation from the sidebar, diagnostic groups, command search and settings links with the Classic action that opens the same destination. Include the Local network and Hosts file pages, specific transfer protocol links, and searchable setting choices. Use synthetic routes and keep all changes behind the existing review and authorization flows.

The current Windows parity suite captures overview, saved targets, reports, diagnostic results, discovery details, packet capture, speed test, Wake on LAN, local configuration, network utilities and all nine App settings categories in both themes. The capture list also includes Welcome, status colors, customization, command search and Help. Screenshots cover those named states. Behavior checks below concern the particular interactions exercised.

The Local network Hosts file tab opens the editor and its review screen. Command search resumes the selected target or website test for the current window and opens named protocols even when the File Transfer page is already open. App settings search includes unselected dropdown choices, and selecting a category clears the search-result separator. The paired scenes exercise the Hosts file tab and clock-option search in both themes. The route tests cover DNS, TLS, Hosts, FTP/FTPS, TFTP and SFTP without contacting devices or starting transfers. Other page captures exercise their fixture states only.

Reviewed 24 captured pairs from the Windows GDI/Edge suite at 1280 by 800, covering Ping, HTTP, SMTP, Wake on LAN, Network discovery, Packet capture, Internet speed, the IPv4 subnet calculator, command search, Help, General and Appearance in both themes. Native had placed Interface size in Appearance and could leave Use local subnet disabled when adapters arrived after page creation. Both differences have focused production-control checks. The Classic capture now supplies the Windows host type so its Interface size control is included. The diagnostic forms retain slight differences in vertical spacing, checkboxes, scrollbar painting and focus outlines. Capture and Speed test were reviewed in their idle states, without real capture or Internet traffic. [Reviewed screenshot pairs](https://github.com/TechSavageWorks/network-toolkit/actions/runs/47750351890)

The Packet capture start row exposed a shared wrapped-row alignment error. Mixed-height controls now align at the bottom of their own line. Persistent scroll thumbs use the more visible theme color and respond to the actual pointer position. The command and Help lists use the Windows default 15 px scroll gutter. Synthetic tests exercise both thumb states, the two themes, wrapping, and keyboard-visible Close focus when Help opens with F1. Unchecked checkbox outlines contrast with the panel by approximately 4.4:1 in dark and 4.2:1 in light. Browser and Native checkbox interiors and focus-ring artwork still differ.

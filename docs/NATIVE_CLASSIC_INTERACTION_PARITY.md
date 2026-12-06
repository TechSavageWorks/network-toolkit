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

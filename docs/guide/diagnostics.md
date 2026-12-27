# Diagnostics

Use Network Toolkit to test reachability, routes, name resolution and TCP connectivity.

## Troubleshoot a connection
On Windows, open **Troubleshoot** in the Diagnose group and select **Start troubleshooting**. It takes about 15 seconds and checks this computer's connection in order: network adapter, IP address, router, Internet, name lookup (DNS), web access, the proxy when one is set, and connection quality. The result names the most likely cause and lists what to try, with a button for the tool that helps.

To find out why one thing does not work, enter it first: a website, a computer name or an IP address. Add a port to check one service, such as `192.0.2.10:3389`. The result then says whether the name, the path, the device or the service is at fault. Only the host and port of a pasted web address are used.

- **It changes nothing.** To renew an address, clear the DNS cache or restart an adapter, use the reviewed actions under **Local network** → **IP configuration**.
- **What it contacts:** your router and DNS servers, Cloudflare (1.1.1.1), Google (8.8.8.8), Microsoft's connection test page (`www.msftconnecttest.com`), your proxy when one is set, and the destination you enter. When a DNS check fails it also looks up `example.com`, and may ask Cloudflare's DNS server.
- **How sure it is:** a firewall or device can ignore a test on purpose, so read the cause as the most likely one. Without a port, only 443, 80, 22, 3389 and 445 are tried.
- Each run is kept in **Reports** for the session. **Copy result** and **Export** include the conclusion and every check.

## Test a host
Open **Test a target** in the Diagnose group and enter the hostname or IP address once. The tabs at the top switch between tests; the target stays the same:
1. **Device check:** name lookup, ping and selected TCP ports in one run.
2. **Ping:** replies, loss and response times. Select *Run until stopped* to keep watching.
3. **Trace route:** the sequence of hops to the target.
4. **DNS:** name lookup and records.
5. **Ports:** whether particular TCP services are reachable.
6. **Monitor:** repeated ICMP or TCP checks with a response-time chart, for a sample count or until stopped.
7. **Details:** hostname, MAC address and model information a single IPv4 device advertises.

In wide windows the Configuration panel sits beside the results: drag the divider to resize it, double-click it to hide it, and use ⇄ at the bottom of the panel (or of its narrow strip when hidden) to move it to the other side. Entry details, device details in Network discovery and packet details in Packet capture have a position menu (Auto, Right, Left or Bottom).

Each tab shows a dot for its latest run against the current target: green finished, yellow running, red failed, faint not yet run. Switching tabs never starts a test. Test a target reopens the test you used last, and command search (Ctrl+Shift+P) still finds every test by its full name (for example Connection monitor or Device details).

Drag a tab to put the tests in the order you prefer, or focus a tab and press Alt+Shift+Left or Right. Test a target and Test a website each keep their own order, and it is kept when you restart the app. By default Test a target lists Monitor, Ping, Trace route, DNS, Ports, Device check and Details.

Ping, Ports, Monitor and Trace route check one target. To check every device on a network or address range, select **Scan a network in Network discovery**; saved ranges also open there. When the Discovery columns are wider than the pane, use the horizontal scrollbar at the visible bottom edge of the results to move sideways without leaving the current rows.

## Test a website
Open **Test a website** and enter the address once:
- **HTTP check:** status, timing, redirects and headers. A bare hostname such as `example.com` is checked as `https://example.com`.
- **TLS certificate:** the server certificate, validity and trust result. A full address such as `https://example.com/login` is checked using its hostname.

HTTP checks send the URL needed for the request. The result and redirect history omit embedded usernames and passwords, query strings and fragments. Review the remaining hostnames and paths before sharing a report.

## Copy and export results

The Windows interface shares these controls across Network discovery, target and website tests, other diagnostic and probe results, the **Reports** summary list, Speed test and its history, network utilities, Local network information and Packet capture result views.

### Copy from a result view

| Control | What it copies |
| --- | --- |
| Copy icon in a column heading | All values in that column from the full filtered result set, in the current sort order, including rows offscreen and on other pages. |
| **Copy** on a row | That row's currently displayed fields, in column order. |
| Main **Copy**, **Copy filtered** or **Copy filtered results** control | Every filtered result in the current sort order, using the currently displayed columns. |

Main Copy and **Text table (.txt)** exports pad columns with spaces and place a dashed divider below the headings. Row Copy uses the same spacing without headings. Multiline values continue within their own columns. Column Copy stays a plain list of values. View or paste text tables in a fixed-width font such as Consolas to keep the columns aligned.

Example with fictional devices:

    IP address  MAC address        Hostname   Response
    ----------  -----------------  ---------  ---------
    192.0.2.10  00:00:5E:00:53:01  switch-01  Responded
    192.0.2.20  00:00:5E:00:53:02  printer    Responded

Row checkboxes build a separate export selection. Opening a row's details or pressing its **Copy** button does not change that selection. The selection checkbox in the heading selects or clears matching rows across all pages. Main Copy and column copy continue to use the full filtered result set, even when only a few rows are checked.

### Choose rows, columns and a format

Open **Export** or **Export results** to choose what to include. The dialog takes a fixed snapshot when it opens, so a continuing test cannot change the rows while you choose. Close and reopen it to include newer results.

1. Set **Results to include**:

   | Choice | Included rows |
   | --- | --- |
   | **Filtered results** (default) | Every row matching the current filters, including other pages, in the current sort order. |
   | **Selected rows** | Only selected rows that also match the current filters. Rows hidden by a filter stay excluded. |
   | **All results** | Every retained result in the snapshot, including rows excluded by the current filters. Choose this explicitly when you need the full set. |

2. Review the column checkboxes for each result set. The currently displayed columns are selected initially. Add other available fields, remove fields, or use **Select all columns** and **Clear columns**.
3. Use **Choose rows** to adjust the snapshot's selection. Click a row or press Space to include or exclude it. **Select filtered rows** selects all matching rows; **Clear selection** clears them.
4. Select **Copy** to put the chosen rows and columns on the clipboard as a text table, or choose an **Export format** and select **Export** to save a file.

| Export format | Use |
| --- | --- |
| **Interactive HTML** (default) | An offline report with search, sortable column headings, a **Columns** menu, **Reset view** and **Print report**. Only the rows and columns included at export are stored in the file. |
| **CSV spreadsheet** | Tabular data for spreadsheets and other tools. |
| **Word document (.docx)** | An editable Word document with formatted result tables. |
| **PDF document** | A paginated report for reading, printing and sharing. |
| **Text table (.txt)** | The chosen result tables with padded columns and a dashed header divider. |

Word and PDF split wide tables into readable column groups, repeat the first selected column to identify each row, and repeat column headings across pages. If the PDF font cannot display a character, it shows a visible [U+code] marker and retains the original Unicode text for copying and extraction.

An empty filter result or selection stays empty. Copy leaves the clipboard unchanged when nothing matches, and the export dialog requires at least one included row and column before **Copy** or **Export** is available. It never substitutes all results for an empty selection.

When a diagnostic also offers **Summary and details**, those fields describe the whole run. Select their columns explicitly to include them alongside the filtered result tables.

In **Reports**, **Export** uses the summary list. **Complete report** is the separate option for full diagnostic records, including JSON for reimport.

## Packet capture
Packet capture records this computer's network traffic while a problem happens, then explains what it found in everyday words. You don't need to know how to read packets.
1. Open **Packet capture**. In **Set up a new capture**, say what the problem is, choose the network connection (Wi-Fi or Ethernet) and, if you know it, enter the website or device that fails. Select **Start**.
2. While it records, try the failing website, app or device once. The recording panel shows the time, the packet count and what to do.
3. Select **Stop and analyse**.

On Windows versions without Windows Packet Monitor (Windows Server 2016, and Windows 10 before version 2004) capture records with Windows network tracing (`netsh trace`), which is built into Windows, so nothing has to be installed. Packets appear after you stop, and stopping can take up to a minute.

The result starts with a verdict, such as *2 problems found* or *No problems found in this capture*. Each problem has a plain headline (for example *The name files.example.com does not exist*), what it usually means and what to check next. **Technical details** and **View example packets** keep the exact evidence.

**Check a website or device** follows one name or address through the recording, step by step: finding its address, reaching it, connecting and its reply. It shows the step where it stopped. It reads the recording only; nothing is sent.

**Packets** lists every packet under a traffic graph. Each bar of the graph is the number of packets recorded in a short stretch of time (the caption says how long, such as 1 s), measured from zero; a mark above a bar means some of its packets carry a clue. Hover a bar for its times, packets, bytes and rates, or click it to list its packets. Hovering a packet in the list marks its bar. The strip beside the list is a map of the capture, one line per packet in the same color as its row, like the Text Editor's Document Map. A bright outline marks the packets on screen and moves down the map as you move through the list. Scroll the mouse wheel over the map to look around without moving the list (scrolling the list brings the map back); drag the outline to move the list, holding it near the map's top or bottom edge to keep going; click a line to go to that packet. A whole-capture map can be added in **Colors & maps**. **Map colors** above the list says what each color means. Change the colors in **Colors & maps**.

**Conversations** shows whether each connection worked, was refused or got no reply, with service names (such as Remote Desktop or Secure web) and device names learned from name lookups in the recording. You can also open a saved PCAP or PCAPNG file.

In the current result view, use **Copy** for all filtered results or **Export results** to choose rows, columns and a format with the [shared result controls](#copy-and-export-results). These actions cover **Troubleshooting**, **Packets**, **Conversations**, **Devices / endpoints** and **Statistics**.

**Troubleshooting** reviews the whole retained capture. Its export states that scope; packet-list filters do not change the findings shown in that view.

**Capture file** opens **Save packet file** for the original packet export options. Choose **File format**, then **Save shown packets** for all packets matching the current search and filters, or **Save all** for the whole capture. PCAPNG and PCAP preserve the original packets for packet analysis tools. CSV summary, JSON report and Text summary are also available here.

A recording sees this computer's traffic, not every device on the network, and encrypted contents stay encrypted. A short recording with no findings does not prove the network is healthy.

## Speed test
**Speed test** measures download, upload, latency (round-trip time) and jitter (how much the latency changes from one reply to the next). It has two tabs.

**Internet** defaults to **Cloudflare Auto**. It measures this computer's connection to the Internet through Cloudflare's public speed test service (speed.cloudflare.com). Select **Start Internet test**. The result also shows the Cloudflare location that answered and the public address it saw.

For a regional download, choose a Hetzner location under **Test server**, then select **Start download test**. Each run reads up to 32 MiB from one HTTPS test file into memory. Hetzner receives the public IP for that request. The result identifies the endpoint and city. Throughput is for one download. [Provider test-file instructions](https://docs.hetzner.com/storage/object-storage/troubleshooting/bandwidth-latency-issues/) · [Provider privacy policy](https://www.hetzner.com/legal/privacy-policy/)

**LAN → File Share (SMB)** uses your existing Windows access. For download, choose an existing nonempty file on a network share. For upload, select **Write temporary file** and enter a network folder where you have write access. The test creates a new file and Windows deletes it on close. Each direction transfers up to 32 MiB. The timing includes storage and cache effects.

**LAN → Toolkit peer** measures the network between two computers that both run Network Toolkit, so you can test a link, a switch or a Wi-Fi access point without the Internet in the way. Nothing else is installed on either computer.
1. On the first computer, open **Speed test** → **LAN** and select **Start server** under *Let other computers test to this one*. It shows this computer's addresses and a six digit access code. Windows may ask whether Network Toolkit may accept connections on your network; allow it for the networks you want to test.
2. On the second computer, open **Speed test** → **LAN**, enter one of those addresses, the port (5299 unless you changed it) and the access code, then select **Start LAN test**.
3. Select **Stop server** on the first computer when you are done. A wrong access code is refused, and after ten wrong codes in a minute that computer has to wait.

Download is data sent from the other end to this computer; upload is the reverse. For Cloudflare and Toolkit peer, both directions use several connections at once (**Connections**, 4 by default) for **Seconds each way** (10 by default, 3 to 30). The first moments of each direction are left out of the result, because a new connection starts slowly. **Latency while downloading** and **while uploading** show how much the latency grows when the link is busy: a large increase points to an overloaded router or link (bufferbloat).

The test moves real data, about 250 MB at 100 Mbps with the default settings and more on faster connections, so avoid it on metered connections. Results depend on Wi-Fi, other traffic, VPNs and the far end; on a fast LAN a computer's own disk, CPU or network adapter can be the limit.

**Copy result** copies the completed test's result fields as a text table. **Export** opens the [shared result selector](#copy-and-export-results) for row, column and format choices. The history has the same column copy, row copy and filtered export controls. It lists tests from this session only and is not saved.

## Other diagnostics
Troubleshoot (Windows), Network discovery, SMTP test, Packet capture and Speed test have their own entries. Adapters, routes, ARP, connections, Wi-Fi and the Hosts file are tabs in **Local network**. Network tests operate only on networks and equipment you are authorized to inspect.

## Safety
Review the chosen target, scope and options before starting any scans. A timeout or an unanswered probe does not by itself prove the device is down. See [Network configuration](network-config.md) for protected system changes.

In the Windows File Share write test, use **Choose folder** to browse to a shared folder or mapped network drive. You can also enter the share path. Cancel keeps your current path. Select **Write temporary test file** to start the measurement.

To pick a share on another computer, choose **Browse server shares**. It opens to the computers on your network (from Explorer's Network folder, your mapped drives and your domain). Choose a computer to see its shared folders, open one, optionally open a subfolder, then select **Use this folder**. **Up** goes back a level. If a computer is not listed, type its name or a known share path and click **Browse**. Shared folders are listed using your Windows account.

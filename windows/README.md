# TcpRoute2 Windows Client

Windows distribution is a portable x64/ARM64 ZIP with a tray-only client. It only
provides simple traffic ingress to the TcpRoute2 core: start/stop the bundled
core, choose Proxy or Wintun capture, configure Windows system proxy, and keep
runtime integration preferences.

There is no main or configuration window. Left-clicking the tray icon opens only
the activity log; closing that window hides it without stopping TcpRoute2. The log
wraps to the window width, including long unbroken messages. Export retains the
original log lines.

The client does not include a TOML editor, subscription parser, multi-profile
manager, or Geo data menu. Configuration is a single `config.toml` beside the
client and core. Geo data updates are handled by the core.

## Tray Menu

Right-click the tray icon for status, Copy proxy, activity log, Start/Stop,
Restart, connectivity check, network mode, outbound interface, runtime settings,
log export, and Quit.

**Copy proxy** offers the HTTP proxy URL or environment variable commands for
CMD and PowerShell. The URL uses the running listener port (or the configured
port when stopped). The commands set `HTTP_PROXY` and `HTTPS_PROXY` to the HTTP
listener and `ALL_PROXY` to its `socks5h://` address; they affect only the
terminal where they are executed.

Proxy mode exposes SOCKS4, SOCKS4a, SOCKS5, HTTP, and CONNECT on one listener.
Optional Windows system proxy settings are restored on stop. TUN / VPN (Wintun)
mode uses the pinned xray-core TUN stack and requests administrator privileges
through UAC. Modes are mutually exclusive; system proxy and LAN controls are
unavailable in TUN mode. Stop before switching modes, interfaces, STUN, QUIC, or
IPv6.

Outbound interface defaults to **Automatic**. The menu lists interfaces whose
status is **UP**, without requiring a gateway for inclusion. Manual selection is
persisted by interface GUID. GUID comparison accepts case and braces. Startup
uses the same UP interface inventory as the menu and maps the GUID to its IPv4
interface index, including logical/hidden interfaces. A selected interface must
have a connected IPv4 default route and usable DNS. An unavailable manual
selection produces a readable error; choose Automatic to allow default-route
selection.

Wintun requires the bundled architecture-matched `wintun.dll`. If Windows has
disabled its IPv6 binding and IPv6 is off in TcpRoute2, startup skips IPv6
interface configuration. Enabling IPv6 requires that binding. When IPv6 is
available, TUN captures it so the core can enforce the IPv6 policy. PowerShell
progress is suppressed and failures are shown as readable text.

TUN address and route setup reuses existing entries on the owned adapter and
corrects their prefix/metric when needed. Newly added entries use ActiveStore so
repeated starts and partially completed setup do not fail on duplicate IPs.
Listener readiness uses a complete local SOCKS5 UDP ASSOCIATE exchange without
contacting an upstream or sending UDP traffic.

Wintun provides process bypass for upstream proxy engines and destination
bypass rules, but no general per-application routing editor, comprehensive leak
blocking, ICMP/ping, or automatic network handover. The DNS gateway supports
A/AAAA; other record types receive NOTIMP. Interface loss stops the session;
restart to select again.

## Configuration Files

The portable directory contains:

```text
TcpRoute2_Windows_x64.exe or TcpRoute2_Windows_arm64.exe
TcpRoute2.exe
TcpRoute2Client.json
config.toml
config.toml.example
geosite.dat
geoip.dat
wintun.dll
```

The client always uses `config.toml` in the application directory and creates a
minimal Direct-only file on first start if it is missing. Edit it with any text
editor; the client does not manage profiles or reload configuration. Restart the
running session after editing. The core itself still accepts `-config <path>` for
command-line use and its default remains `config.toml` in the working directory.
If the client has an active session, stop and start it (or choose **Restart**) to
apply configuration edits.

Single-file operation is the normal mode: `TcpRoute2Client.json` is optional
and is not created on first start. The client initializes these built-in
defaults in memory:

- Proxy mode (`UseWintun=false`), automatic outbound interface, automatic local
  upstream proxy bypass, system appearance and system language;
- System proxy, Allow LAN, STUN, QUIC, IPv6, custom process bypass, and
  destination bypass rules are off/empty;
- Language and appearance follow the system.

After the user changes any client setting from the tray menu (or uses a client
command-line action such as `--start-wintun`), the client creates
`TcpRoute2Client.json` and persists the full preference set. On later starts, if
`TcpRoute2Client.json` exists, those values override the built-in defaults.
Runtime recovery metadata stays in the temporary runtime directory and does not
create the user preference file.

When persisted, client preferences are stored in `TcpRoute2Client.json`:

```json
{
  "AllowLan": false,
  "SystemProxyEnabled": false,
  "AllowStun": false,
  "AllowQuic": false,
  "EnableIpv6": false,
  "UseWintun": false,
  "OutboundInterfaceId": "",
  "TunAutoBypassLocalProxies": true,
  "TunBypassProcesses": [],
  "TunBypassRules": [],
  "Appearance": "system",
  "Language": "system"
}
```

`UseWintun=true` selects TUN. An empty `OutboundInterfaceId` selects Automatic;
the tray menu can select an UP interface and write its GUID. Appearance accepts
`system|light|dark`; it only controls the activity-log window light/dark colors
(the old main-window Mica theme is no longer present). Language accepts
`system|en|zh-Hans|zh-Hant`.

Removed client fields from older configurations (`SelectedConfigId`,
`Subscriptions`, `AutoReloadClientSettings`, `GeoDataLastSuccess`,
`GeoDataLastError`, `ExecutablePath`) are ignored and omitted on the next save.
Network recovery and proxy recovery metadata are stored separately in the client
runtime directory under the system temporary directory. Existing recovery
metadata in older `TcpRoute2Client.json` files is retained during migration.
Upgrades also import the former `TcpRouteClient.json` when the new preferences
file is absent. The old Wintun/runtime identifiers remain stable for recovery.

Client JSON is read at client startup if present. External preference edits
take effect after restarting the tray client; changes to `config.toml` take
effect after restarting the core/session. The tray menu creates or updates the
preference file on the first user setting change.

STUN, QUIC, and IPv6 default off. STUN permits recognized discovery traffic
(common STUN ports or STUN packet signatures); QUIC permits UDP port 443, rather
than recognizing QUIC on every possible port; IPv6 permits locally known IPv6
destinations and DNS candidates. A remote upstream controls the address family
when it resolves the destination itself. All three switches are locked while a
session is active or starting.

### TUN Destination Bypass

`TunBypassRules` in `TcpRoute2Client.json` adds destination IP/CIDR and port
exceptions independently of process bypass. It defaults to an empty array.

```json
"TunBypassRules": [
  { "Destinations": ["192.168.0.0/16", "10.0.0.0/8"] },
  { "Network": "udp", "Ports": ["123"] },
  {
    "Network": "tcp",
    "Destinations": ["203.0.113.10", "2001:db8::/32"],
    "Ports": ["443", "8000-8100"]
  }
]
```

The first rule bypasses the listed IPv4 networks on all TCP/UDP ports. The
second bypasses UDP destination port 123 on any IP. The third requires TCP, one
of the listed destination addresses/networks, and one of the listed ports.

`Network` accepts `any` (default), `tcp`, or `udp`. A rule must supply at least
one destination or port. Omitted or empty `Destinations` means any destination;
omitted or empty `Ports` means any port. Values within each list are alternatives;
the protocol, address, and port conditions in the same rule must all match.
Rules are alternatives and evaluated in order. Ports are strings from `1` to
`65535`, with inclusive ranges such as `8000-8100`. Destinations are IPv4/IPv6
addresses or CIDRs, not domains, source addresses, or local listening ports. Host
bits in a CIDR are masked. IPv4-mapped literals are accepted as IPv4; use
ordinary IPv4 CIDRs rather than IPv4-mapped IPv6 CIDRs. Zone IDs are unsupported.

Explicit bypass rules override routing rules and the application STUN/QUIC/IPv6
restrictions, like upstream-process bypass; unmatched flows retain existing
policy. The synthetic TUN DNS gateway still uses the core resolver. Activity
output identifies the matched rule number. These rules affect only captured TUN
TCP/UDP connections and do not change SOCKS/HTTP proxy-mode routing or install
persistent Windows routes. Invalid rules reject startup.

### TUN Upstream Process Bypass

`TunAutoBypassLocalProxies` defaults to `true`. The core finds the Windows
process listening on a configured local HTTP/HTTPS/SOCKS upstream endpoint,
including nested `upProxy` URLs and name references. It recognizes `localhost`,
loopback IPs, and literal IPs assigned to this computer. Custom local hostnames
and other upstream URL types require an explicit process entry. Listener
ownership is refreshed for each new flow.

TCP ownership uses the full local/remote connection tuple; UDP ownership uses
the bound endpoint and rejects ambiguous owners, following the Windows owner
tables. When a captured TCP/UDP connection belongs to that process, the core
forwards it directly through the selected physical interface, without upstream
selection, HTTP/SNI inspection, or application STUN/QUIC/IPv6 restrictions. This
prevents proxy loops. Flows without an explicit destination or process bypass
still follow routing rules. Bypassed flows appear in the activity log. The
mechanism forwards captured connections; it does not install WFP rules.

If the listener and network engine are different processes, add the actual
engine executable to `TunBypassProcesses`:

```json
"TunBypassProcesses": ["C:\\Proxy\\engine.exe", "another-engine.exe"]
```

A full executable path matches that path, ignoring case; a filename matches all
processes with that filename. Wildcards and child-process inheritance are not
supported. Connections whose owner cannot be identified, including UDP endpoints
shared by different PIDs, are rejected while process bypass is active unless an
explicit destination rule matches, to prevent recapture loops. This is a proxy-
loop safeguard, not a system-wide firewall or leak blocker.

## Geo Data

`geosite.dat` and `geoip.dat` stay beside the core. The core now owns Geo data
updates; the Windows client no longer downloads or manages Geo data itself.
Configure optional sources and schedules in `config.toml`:

```toml
[[GeoData]]
Type="geosite"
URL="https://example.invalid/geosite.dat"
ChecksumURL="https://example.invalid/geosite.dat.sha256sum"
UpdateInterval="24h"

[[GeoData]]
Type="geoip"
URL="https://example.invalid/geoip.dat"
ChecksumURL="https://example.invalid/geoip.dat.sha256sum"
UpdateInterval="0"
```

- With no `[[GeoData]]` entries, built-in release addresses and checksum URLs are
  used for manual updates, and the schedule is off (`0`).
- If `URL` is omitted, the built-in release address for that type is used.
- If `ChecksumURL` is omitted or empty, no checksum file is fetched or verified
  for that explicit source.
- `UpdateInterval` is `0` (manual) or a Go duration such as `24h`, `1h30m`,
  at least `1m`. Positive intervals let the core refresh periodically.
- Failures or checksum mismatches retain the previously installed files and are
  retried; the verified pair is replaced together.
- Missing files cause the core to attempt a verified download at startup. Run
  `TcpRoute2.exe -config config.toml -update-geo` for an immediate manual update;
  if automatic download fails, the core error includes manual download URLs and
  instructions.

## Activity Log

Activity reads UTF-8 stdout/stderr into bounded memory: at most 1,000 lines,
2,048 characters each. Left-click opens the activity log; closing hides it. Use
**Export activity log...** to save the current lines. Normal operation creates
no `logs/` directory or log files.

## Build And Package

```powershell
cd windows
dotnet run --project .\TcpRouteTray\TcpRouteTray.csproj
powershell -ExecutionPolicy Bypass -File .\package-tray.ps1 -Runtime win-x64
```

On macOS, cross-build or package with:

```bash
dotnet build windows/TcpRouteTray/TcpRouteTray.csproj -p:EnableWindowsTargeting=true
bash windows/package-tray.sh win-x64
bash windows/package-tray.sh win-arm64
```

Run the portable client self-tests on Windows or with the .NET roll-forward
runtime available:

```powershell
dotnet run --project windows/TcpRouteConfigSelfTest/TcpRouteConfigSelfTest.csproj
```

The tray client executable cannot run on macOS because
`Microsoft.WindowsDesktop.App` is Windows-only. Cross-builds and configuration
self-tests do not verify Windows UAC, drivers, registry changes, or live routing;
these require a Windows machine.

The core must first exist under `../.build/release-core`, or be selected with
`TCPROUTE_EXE` for the shell packaging script. Packaging verifies the downloaded
Geo pair and Wintun. Versioned ZIPs and `SHA256SUMS.txt` belong under root
`dist/`; expanded packaging trees use temporary directories.

`TcpRoute2Client.ps1` remains a debugging/automation fallback using the single
`config.toml`.

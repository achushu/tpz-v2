# Reference relay host setup

How to run a relay on a machine with one network interface on the judging
LAN and one on a public network, so that attendees follow the schedule and results on their own phones
without ever touching the judging network. The relay is the same `tpz` program started with `tpz relay`;
it fetches the public feed from the scoring server and serves the public results page from a local copy.
It has no handler that forwards, proxies or rewrites a request towards the feed, and the host settings
below make sure the operating system does not route anything either.

The organizer runs the competition from the admin panel.

The relay works on a public network with no internet at all, such as a venue guest Wi-Fi.

## The parts

| | Judging LAN | Public network |
|---|---|---|
| Scoring server | `tpz serve -feed-listen <LAN address>:8081` serves the feed on the LAN only | not connected |
| Relay host | interface A, fixed address on the LAN | interface B, address on the public network |
| Relay program | fetches `http://<server LAN address>:8081/feed` every 2 s with its key | serves viewers on `http://<interface B address>:8082/` |
| Attendees' phones | not connected | open the relay's address, no login |

1. On the organizer laptop, open the admin panel, **Settings → Public results**: turn the
   public feed on, choose how names appear, and save; under *Relay keys* issue a key with a name for this relay. The key is
   shown once; copy it to the relay host only. Revoke it there if it leaks.
2. Start the server with the feed bound to its LAN address, so the feed is never offered on another
   interface: `tpz serve -location <folder> -feed-listen 10.0.0.5:8081` (replace with the server's LAN
   address; `-feed-listen off` disables the feed listener entirely).
3. On the relay host, write `relay.yaml`:

   ```yaml
   feed: http://10.0.0.5:8081/feed     # the server's feed address on the judging LAN
   key: rk_…                           # the relay key, kept only on this host
   interval: 2s                        # how often to check (default)
   stale: 30s                          # mark the copy stale when older than this (default)
   listen: 192.168.50.20:8082          # the PUBLIC interface's address and port
   copy: relay-feed.json               # the local copy, kept across restarts
   ```

   and run `tpz relay` (or `tpz relay -config /path/relay.yaml`). Every value has a default except `feed`
   and `key`; flags override the file. The program prints the address viewers open.
4. Point the venue's guest Wi-Fi captive page or a printed QR code at `http://192.168.50.20:8082/`.

## Host configuration

The host never routes between its two networks, and its firewall lets in only the viewers and out to the
judging LAN only the relay's fetch. The commands are for the two kinds of machine likely to be used.

### Linux (Debian/Ubuntu, nftables)

Interface names here: `lan0` on the judging LAN, `pub0` on the public network. Replace them and the
addresses with yours.

```bash
# 1. No forwarding between interfaces, ever.
sudo sysctl -w net.ipv4.ip_forward=0
sudo sysctl -w net.ipv6.conf.all.forwarding=0
echo 'net.ipv4.ip_forward = 0' | sudo tee /etc/sysctl.d/90-relay.conf
echo 'net.ipv6.conf.all.forwarding = 0' | sudo tee -a /etc/sysctl.d/90-relay.conf

# 2. The LAN interface: a fixed address, no default route, no DNS from the LAN.
#    (NetworkManager: nmcli con mod lan0 ipv4.method manual ipv4.addresses 10.0.0.20/24 ipv4.never-default yes)
#    The public interface may take the public network's default route if it has one.

# 3. Firewall: outbound on the LAN only to the server's feed port; inbound only to the relay's web port.
sudo nft -f - <<'EOF'
flush ruleset
table inet relay {
  chain input {
    type filter hook input priority 0; policy drop;
    ct state established,related accept
    iif lo accept
    iifname "pub0" tcp dport 8082 accept          # viewers reach the relay's page only
    iifname "pub0" icmp type echo-request accept  # harmless; drop it too if preferred
    # nothing inbound on lan0 at all
  }
  chain forward {
    type filter hook forward priority 0; policy drop;   # belt and braces beside ip_forward=0
  }
  chain output {
    type filter hook output priority 0; policy drop;
    ct state established,related accept
    oif lo accept
    oifname "lan0" ip daddr 10.0.0.5 tcp dport 8081 accept   # the relay's own fetch, and nothing else
    oifname "pub0" accept                                    # answers to viewers (and DHCP/DNS on the public side)
  }
}
EOF
sudo sh -c 'nft list ruleset > /etc/nftables.conf' && sudo systemctl enable nftables

# 4. No other network services on the host: check and stop what is listening.
sudo ss -tulpn
```

### Windows 10/11

With the LAN adapter named `LAN` and the public adapter `Public`:

```powershell
# 1. No routing between adapters (off by default; make sure).
Set-NetIPInterface -Forwarding Disabled
Set-ItemProperty HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters -Name IPEnableRouter -Value 0

# 2. LAN adapter: fixed address, no gateway, no DNS.
New-NetIPAddress -InterfaceAlias LAN -IPAddress 10.0.0.20 -PrefixLength 24
Set-DnsClientServerAddress -InterfaceAlias LAN -ResetServerAddresses

# 3. Firewall: block everything by default, then allow the two flows.
Set-NetFirewallProfile -All -DefaultInboundAction Block -DefaultOutboundAction Block
New-NetFirewallRule -DisplayName "relay fetch"   -Direction Outbound -Action Allow -Protocol TCP -RemoteAddress 10.0.0.5 -RemotePort 8081 -InterfaceAlias LAN
New-NetFirewallRule -DisplayName "relay viewers" -Direction Inbound  -Action Allow -Protocol TCP -LocalPort 8082 -InterfaceAlias Public
New-NetFirewallRule -DisplayName "relay public out" -Direction Outbound -Action Allow -InterfaceAlias Public
# Allow DHCP on the public adapter if the public network assigns addresses:
New-NetFirewallRule -DisplayName "relay dhcp" -Direction Outbound -Action Allow -Protocol UDP -RemotePort 67 -InterfaceAlias Public

# 4. Nothing else listening: review and stop services such as file sharing and remote desktop.
Get-NetTCPConnection -State Listen | Sort-Object LocalPort
```

### Either machine

- The relay key lives only in `relay.yaml` on this host. Treat the file as the key.
- Run the relay as an ordinary user, not as administrator or root.
- Leave the relay running for the day; it keeps serving its last copy through any LAN outage and resumes by
  itself. On restart it serves the copy it kept on disk until the first fetch succeeds, marked
  stale.

## Isolation tests

Run these from a phone or laptop on the **public** side after the host is set up. Every one must fail,
except the relay's own page. Write the date and the outcome in the competition's rehearsal notes.

| # | From the public side | Expected |
|---|---|---|
| 1 | Open `http://<relay public address>:8082/` | The results page loads and shows "Last updated hh:mm" |
| 2 | `ping 10.0.0.5` (the scoring server) and `ping 10.0.0.20` on its LAN address | No reply; the host does not route and the LAN address is not reachable from the public side |
| 3 | Open `http://10.0.0.5:8080/` and `http://10.0.0.5:8081/feed` | Cannot connect |
| 4 | Open `http://<relay public address>:8082/api/time`, `/ws`, `/admin`, `/feed`, `/relay/state?url=http://10.0.0.5:8080` | 404 for every path; only `/`, `/results`, `/relay/state`, `/relay/status` and the page's own files exist |
| 5 | `curl -x http://<relay public address>:8082 http://10.0.0.5:8080/api/time` (use the relay as a proxy) | 404 or 400; nothing is forwarded |
| 6 | `curl -H "Host: 10.0.0.5:8080" http://<relay public address>:8082/api/time` | 404 |
| 7 | Port scan the relay's public address (`nmap -p- <address>`) | Only 8082 open |
| 8 | On the relay host, `sudo ss -tulpn` / `Get-NetTCPConnection -State Listen` | Only the relay's 8082 listening (and the system's DHCP client) |
| 9 | Unplug the LAN cable from the relay host for a minute, watch a phone | The page keeps working and the banner turns to "the relay has not reached the scoring server since"; it clears within a few seconds of reconnecting |
| 10 | Restart the relay program | The page is served at once from the kept copy, marked stale until the first fetch |

The relay program's own guard is tested in the build (`internal/relay`): no crafted path, absolute-URI or
CONNECT request produces any request from the relay to the feed. The host-level rows above are checked
on the actual relay machine during the rehearsal, since they depend on its interfaces and
firewall, and recorded there.

## Capacity

The relay holds no per-viewer state and answers a viewer that already has the current revision with a
304 and no body, so a phone polling every two seconds costs one small request. The load test run on a
release candidate serves 500 simulated viewers (2,500 requests) from one relay in well under a second;
on venue Wi-Fi the access point, not the relay, is the limit.

The feed's revision moves only when what the public sees does, so between published results the phones
download nothing. When it does move, every phone asks for the new copy within one interval: the relay
compresses it once and sends that to all of them (about a tenth of its size at capacity), and the
page's files the same way. The organizer can turn this off on **Settings → Compression** in the admin
panel ("Compress the feed and what relays send") if a public network or a phone turns out not to
take it; the relay follows with its next fetch, and compresses again whenever it is started.

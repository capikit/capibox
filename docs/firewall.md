# Firewalls and networks

Two questions are answered here: who may come in from outside, by the address they come from, and which containers may talk to each other.

## Open an address only to your office

A [domain](domains.md) is open to everyone until you say otherwise. This file limits one to a list of addresses:

```yaml
# office.yaml
kind: addresses
name: office
cidrs: [203.0.113.7, 198.51.100.0/24]
hostnames: [home.example.org]
---
kind: domain
name: admin.example.com
to: site
allow: [office]
```

The first part makes a list called `office`, with one address, a range of them, and the name of a place whose address changes. The second is a domain that only the addresses of the list may open.

1. Put your own addresses in the file and run `capibox apply -f office.yaml`.
2. Open `https://admin.example.com` from the office. The page opens.
3. Open it from another place, such as a phone off the Wi-Fi. It answers `Forbidden`.

To know which address the office arrives with, open the domain from there and run `capibox domain logs admin.example.com`: each line has the address of the visitor. In the panel, lists are in **Addresses**, and a domain has the field **Allowed visitors**.

| On the domain | Who comes in |
|---|---|
| Neither field | Everyone |
| `allow: [office]` | Only the addresses of the list |
| `deny: [198.51.100.9]` | Everyone except that address |
| Both | Who is allowed and not denied |

Each entry is an address, a range, or the name of a list of the workspace. When the list in `allow` is empty, nobody comes in.

## One rule for several addresses

A firewall covers several domains at once, one path of a domain, or the ports that containers publish:

```yaml
kind: firewall
name: staff
domains: [admin.example.com, shop.example.com/reports]
containers: [blog-db]
allow: [office]
mode: observe
```

| Field | What it says | When left out |
|---|---|---|
| `domains` | Domains, or one path of a domain | None, if there are `containers` |
| `containers` | Containers whose published ports it covers | None, if there are `domains` |
| `allow`, `deny` | The same as on a domain | Everyone comes in |
| `through` | Where the connection itself must come from, such as a proxy in front of the server | Anywhere |
| `mode` | `enforce` refuses, `observe` only takes note | `enforce` |

Without `domains` and `containers`, it covers every domain and published port of the workspace. When several rules cover the same address, a visitor has to pass them all, the one on the domain included.

A path has to be one of those in the `to` of the domain. To protect only `/reports`, write it there as well, even when it leads to the same container: `to: {/: site, /reports: site}`.

No rule covers the panel, so a wrong one closes a site and never your way back to correct it.

### Try it before it refuses anybody

1. Apply the rule with `mode: observe`, as above, and leave it for a day or two while people work.
2. Run `capibox firewall show staff`. It says how many visits it would refuse, and the address and the time of the latest ones.
3. When somebody who should come in is there, add their address to the list.
4. Run `capibox firewall edit staff --mode enforce`. From now on it refuses.

`capibox domain logs admin.example.com --status 403` shows each visit that was refused. On a published port the connection is closed without an answer, and `capibox container visits blog-db` shows it.

## Lists that keep themselves up to date

| Field | What goes in it |
|---|---|
| `cidrs` | Addresses and ranges that you type |
| `hostnames` | Names. capibox finds out the address of each |
| `urls` | Pages with an address or a range on each line, as some services publish |

Names and pages are read again every hour, or every so many minutes as `refreshMin` says. When one does not answer, the list stays as it was and is tried again within 5 minutes. `capibox addresses refresh office` reads them now. Rules use a list by its name, so a change in it reaches all of them.

## Keep containers apart

The containers of a workspace share the network `default`: they reach each other by name, and they reach the internet. Two workspaces never reach each other. To keep some containers apart inside a workspace, give them a network of their own:

```yaml
kind: network
name: backend
---
kind: container
name: store
image: nginx:1.27-alpine
port: 80
network: backend
```

Only containers with `network: backend` reach `store`. A domain can still lead to it. A container is in one network, so put there everything that has to talk to it. With `network: none`, a container has no network at all, not even the internet.

## One name for several containers

A container with a port already has a name for the others, such as `site:80`, which shares the requests among its copies. A service is a name of its own for several containers, found by their labels:

```yaml
kind: service
name: all-web
match: {app: web}
ports: [80]
```

It reaches every container that has `labels: {app: web}`. Others use `http://all-web`, and a domain can lead to it with `to: all-web`.

## When it does not do what you expected

| What happens | What to do |
|---|---|
| The office is refused too | It arrives with another address, perhaps an IPv6 one. Find it in `capibox domain logs` and add it to the list |
| All visits come from the same address | There is a proxy in front of the server. Put its address in `trusted_proxies`, in the [settings](settings.md#addresses-and-https) |
| `is not an address, a range or the name of an addresses list` | Make the list first, in the same workspace |
| `has no path /reports of its own` | Write the path in the `to` of the domain, with where it leads |
| `names the path /reports of this domain` | A firewall covers the path you are taking out of the domain. Take it out of the firewall first |
| **A domain or container it names is gone** | The rule protects nothing there. Correct the name in the firewall |
| A list or a network cannot be deleted | The message says who uses it. Take it out of there first |
| The site has to open to everyone again | `capibox domain edit admin.example.com --set allow=null` |

These rules are for the visitors of domains and published ports. The rest of the server, such as SSH, needs the firewall of its own system: see [Ports to open](install.md#ports-to-open).

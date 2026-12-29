# Domains

A domain says where an address leads: `shop.example.com` to the container `site`, with HTTPS. This page also shows how to split an address between containers, who may come in, and how to open a port instead.

## The first one

The internet has to reach your server, and automatic HTTPS has to be on. [Install](install.md#give-the-panel-an-address) does this once, for all the domains you add later.

1. Where you bought the domain, create a record of type `A` with the name `shop` and the address of your server, such as `192.0.2.10`.
2. Say where the name leads, with a command or a file:

```bash
capibox domain create shop.example.com --to site
```

```yaml
kind: domain
name: shop.example.com
to: site
```

3. In a minute or two `https://shop.example.com` opens. `capibox domain why shop.example.com` says how far it got, and then the address it opens at. `capibox domain list` and the panel have that address too, as soon as somebody can open it.

In the panel, open **Domains** and choose **New domain**. Write the name in **Domain** and pick the container in **Goes to**. The page of the domain shows the way to the container, and who came:

![The page of a domain: the way from the address to the copies, and below it the visits](images/domain.png)

On your own computer, names that end in `.localhost` need no record and have no HTTPS. With capibox at `http://127.0.0.1:7171`, the domain `shop.localhost` opens at `http://shop.localhost:7171`.

## Where it leads

| To send | Write |
|---|---|
| Everything to a container | `to: site` |
| To another port of the container | `to: site:9000` |
| Each path to a container | `to: {/: site, /api: api}` |
| Every name under a domain | `name: "*.example.com"` |
| On to another domain | `redirect: example.com`, in place of `to` |
| Nowhere yet, to keep the name | Leave `to` out. Visitors see "not found" |

When more than one path fits, the longest wins. An address that fits none answers "not found". In a command, repeat the flag: `--to /=site --to /api=api`.

A path can also share its requests between two containers, or reach the container without its first part:

```yaml
to:
  /: {site: 90, site-next: 10}
  /api: {to: api, stripPath: true}
```

Here 10 of every 100 requests go to `site-next`. The choice is made at each request, so one person may meet both. The container `api` receives `/api/orders` as `/orders`.

People also type `www.example.com`. Give that name a domain of its own, which sends them on to the page they asked for in the plain one:

```yaml
kind: domain
name: www.example.com
redirect: example.com
```

Browsers remember this answer for a day, so a change of mind takes as long to reach who already came.

## HTTPS

Each domain gets its certificate soon after you save it, and a new one before that one ends. Visitors who arrive by HTTP are sent to HTTPS. The certificate comes from one of three places:

| Certificate | For | Where to turn it on |
|---|---|---|
| Automatic | A server that the internet reaches | `acme.enabled`, in the [settings](settings.md#addresses-and-https) |
| Through a DNS service | A private network: at home, at the office or behind a VPN | [`capibox admin https`](install.md#on-a-network-at-home-or-at-the-office) |
| Your own | A certificate you already have | `tls.cert_file` and `tls.key_file`, in the settings |

The DNS service gives the server one name, such as `harbor-coffee.duckdns.org`, and its certificate also covers the names right under it. A domain like `*.example.com` needs one of the last two, because automatic certificates are for one name each.

Turning on one of the first two accepts the agreement of the authority that gives the certificates: Let's Encrypt, unless `acme.directory` names another.

In a domain, `tls: off` keeps it on plain HTTP and `tls: manual` uses only your own certificate.

## Who may come in

A domain is open to everyone until you say otherwise. This one opens only to one address and one range:

```bash
capibox domain edit shop.example.com --allow 203.0.113.7,198.51.100.0/24
```

[Firewalls and networks](firewall.md) shows lists of addresses with a name, and rules for many domains at once.

## Publish a port instead

A program that is not opened with a browser, such as a database, can have a port of the server:

```bash
capibox container edit blog-db --publish 30306:3306
```

Now `192.0.2.10:30306` leads to port 3306 of the container. The server accepts ports 30000 to 30999, unless `routes.tcp_ports` in the [settings](settings.md) says otherwise. Anyone may try a published port, so [limit it](firewall.md#one-rule-for-several-addresses), and open it in the firewall of your hosting company. `capibox container visits blog-db` shows who connected.

If you alone need the port, do not publish it. `capibox container port-forward blog-db 3306` brings it to your computer, through your sign-in.

## Everyday tasks

| I want to | Command | In the panel |
|---|---|---|
| Know whether it works | `capibox domain why shop.example.com` | **The path to it** |
| Send it somewhere else | `capibox domain edit shop.example.com --to site-next` | **Edit** |
| Ask it for a page | `capibox domain check shop.example.com --path /menu` | **Check the address** |
| Delete it, with its record of visits | `capibox domain delete shop.example.com` | **Actions**, **Delete** |

## See who came

Every request is written down: when, from which address, what it asked for, the answer and how long it took. What comes after `?` is left out. The records are kept for 14 days.

```bash
capibox domain logs shop.example.com --since 1h --status 5xx
capibox domain usage --since 7d
```

The first shows the requests that failed in the last hour. The second sums up each domain of the workspace. In the panel, both are in **Access**, on the page of the domain.

## A domain belongs to one workspace

The first workspace that uses a domain has every name under it. When Marketing uses `example.com`, Sales cannot create `shop.example.com`. Only the domain where the panel itself answers is shared, name by name.

## Change the address of the panel

The panel has a domain too. It is in the workspace System, which only administrators of the server see. A domain cannot change its name, so make another one and delete the old:

1. Create the record for the new name, as for any domain.
2. Run `capibox domain create panel.example.com --to panel --workspace System`.
3. Open the new address and sign in.
4. Run `capibox domain delete capibox.example.com --workspace System`.

From then on `capibox` on each computer needs the new address too: `capibox login https://panel.example.com`.

When an address does not open, see [Troubleshooting](troubleshooting.md#an-address-does-not-open).

# Setting up a Wii U

This guide connects Super Mario Maker on a modded Wii U (Aroma + Inkay) to a home server. Use server version 0.1.2 or
later.

## How it works

[Inkay](https://pretendo.network/docs/install/wiiu), Pretendo's Wii U plugin, redirects the console's network addresses
to Pretendo and turns off its certificate checks. You then set the console's Internet connection to use the home server
as an **HTTP proxy** (port 8888). The proxy hands Super Mario Maker's login, game server and level downloads to the home
server.

The console's own programs (Wii U Menu, friend list, Miiverse) also go online, and the home server doesn't provide those
services. The server can handle them two ways:

| Mode | The console's own programs | Needs |
|---|---|---|
| **Pretendo pass-through** (default) | are passed on to the real Pretendo Network, so the rest of the console works normally | a Pretendo account on the console |
| **Games only** (`SMM_PROXY_PRETENDO=0`) | get no answer; the console acts as if it were offline until a game asks | `smm-server account adopt` (section 2) |

The home server never answers those programs itself. Half-answering them makes games hang on their loading screen.

In pass-through mode, the console's login (including its password hash) passes through the server on its way to
Pretendo, just as it would through your router. The server doesn't log it.

## What you need

- **A Wii U running Aroma**, set up with <https://wiiu.hacks.guide/>. Read its warnings: modding carries a small risk.
- **Super Mario Maker** with its v240 update, installed on the console.
- **A network account on the console.** For pass-through mode, a [Pretendo account](https://pretendo.network/account).
- **The server**, running on a computer on the same network.

**Don't remove your Nintendo Network ID from the console.** It isn't needed, and removing it loses access to your
purchased games.

## 1. Install Inkay

1. Open **Aroma Updater**, press A to check for updates, press R for page 2, select **Inkay**, press A, then + to
   confirm. The console restarts.
2. "Using Pretendo Network" appears briefly at the top left while the console starts.

## 2. Give the server your player ID

The console rejects a login whose player ID differs from its own (error **102-2932**), so the server must know the
account's real ID.

- **Pass-through mode: nothing to do.** The server reads the ID from Pretendo's reply when the console logs in. The log
  shows `account: learned the real player ID of "<name>" from Pretendo`.
- **Games-only mode:** copy the ID from the console's account file.
  1. Run [Dumpling](https://github.com/emiyl/dumpling) on the Wii U and dump the online files.
  2. Stop the server, then run this next to the server program:
     ```
     smm-server account adopt "<dump>/<user>/mlc01/usr/save/system/act/<number>/account.dat"
     ```

If an archived maker happens to have your player ID, the server moves their levels to a number of their own. Nothing
needs doing.

## 3. Point the console at the server

1. On the computer, allow **TCP 8080, 8888 and 9000** and **UDP 60000 and 60001** through the firewall for **all network
   types**. Windows often marks Wi-Fi as Public, and its own prompt only allows Private networks.
2. Start the server. Its window shows the proxy address and port to use. If it picked the wrong address, set
   `SMM_PUBLIC_HOST` in `data/settings.env` and restart.
3. On the Wii U, open **System Settings > Internet > Connect to the Internet > Connection List**, choose the connection in
   use, then **Change Settings**.
4. Under **Proxy Settings**, choose **Set**, then enter:
   - proxy server: the computer's address
   - port: **8888**

   Choose **Don't Use Authentication**, save, and run the connection test (it should pass).
5. Restart the console.

To go back to Nintendo's remaining services (for example the eShop), turn the proxy off in the same menu. Then turn off
Inkay's network: press **L + Down + SELECT**, open Inkay, and set "Connect to Pretendo network" to off.

## 4. Play

Start Super Mario Maker and open **Course World** or the **100 Mario Challenge**.

On the first start, the game may say **"This service is currently unavailable"**. The level pool is still nearly empty.
Wait a few minutes (the server log shows `Level pool` progress) and try again. This only happens until the pool has filled.

## Troubleshooting

Set `SMM_TRACE=1` in `data/settings.env`, restart the server, repeat the problem, and read the newest file in the `log`
folder.

### Error codes

| Code | Meaning | Fix |
|---|---|---|
| **102-2932** | Wrong player ID | Use pass-through mode, or run `smm-server account adopt` (section 2). |
| **102-2160** | The console rejected the server's certificate | Inkay is off. Check that "Using Pretendo Network" appears at boot and that "Connect to Pretendo network" is on. |
| **102-2152** | The login never completed | Update to server version 0.1.2 or later. |
| **106-0112** | The console can't reach the game server | Allow UDP 60000 and 60001 for all network types, and check that the server window shows an address the console can reach. |
| **104-1970** | A SpotPass download failed | SpotPass is Pretendo's service, not this server's. Try again later. |

### Other problems

| What you see | Fix |
|---|---|
| Nothing appears in the server log when the console connects | The proxy setting, address or port is wrong, or the firewall blocks TCP 8888. `curl http://<address>:8888/` from another computer should answer. |
| The game hangs on its yellow loading screen | Use pass-through mode (the default). If it hangs even with the server off, the problem is the game or the console. |
| Picking up a Mystery Mushroom with certain costumes (105, 117, 121-123) freezes the game | Pretendo's SpotPass service delivers broken files for these costumes. It's not a server problem, and has to be fixed on Pretendo's side. |
| Levels start downloading but never play | The console can't reach TCP 9000, or `SMM_PUBLIC_HOST` is wrong. |
| The Wii U Menu looks signed out | Normal in games-only mode. Don't enter a password. |
| `Account X expected, got Y` in the log | Run `smm-server account adopt` on the right user's `account.dat`. |

### Diagnostic settings

| Setting | Effect |
|---|---|
| `SMM_PROXY_ANSWER=1` | Answer requests the server doesn't handle with HTTP errors instead of dropping them |
| `SMM_PROXY_SPOTPASS=1` | Accept SpotPass connections and log what the console asks for |
| `SMM_PROXY_BLOCK_SPOTPASS=1` | In pass-through mode, drop SpotPass connections instead of passing them to Pretendo |
| `SMM_PROXY_DROP_ALL=1` | Drop every proxy connection, to check whether the server's answers cause a problem |
| `SMM_ACCOUNT_SYSTEM_TITLES=1` | Answer the console's own programs like a game (causes the loading-screen hang) |

### Reporting a problem

Include:
- the console's error code and what you were doing;
- the newest file in the server's `log` folder (it contains your account name and local address; remove those if you
  prefer);
- the console's firmware and Aroma version, and whether it's wired or on Wi-Fi.

Never share `data/secrets.json`.

## Not supported

- **SSSL** (the hack-free, DNS-based setup).
- **Creating or linking accounts** through the home server.
- **The Nintendo 3DS.**

## Good to know

- **No passwords.** Anyone on your network can log in to the server. Don't forward its ports on your router.
- **Backups.** Copy the `data` folder while the server is stopped, including `secrets.json`.

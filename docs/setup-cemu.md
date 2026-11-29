# Setting up Cemu

This guide connects Super Mario Maker in Cemu to a home server, with Course World, the 100 Mario Challenge, and creator
names and Miis.

## What you need

- **A PC** for the server and Cemu. They can be the same PC.
- **Your own Wii U** with homebrew (Aroma or Tiramisu), Super Mario Maker and its v240 update. Cemu needs online files
  that only your console has.
- **Cemu 2.6** from <https://cemu.info>. Development builds crash with this game.
- **The server**, from the [latest release](https://github.com/littlefreak3000/smmserver/releases/latest).

## 1. Start the server

1. Unzip the server and run it. On Windows, double-click `smm-server.exe` and allow it through the firewall.
2. Leave the window open. It shows this PC's address and creates a `data` folder next to the program.

The first start fills the level pool in the background: lists work after a few minutes. If the address in the window is
wrong, set `SMM_PUBLIC_HOST` in `data/settings.env` and restart.

## 2. Install the game

Install the base game and the v240 update in Cemu: **File > Install game title, update or DLC**.

## 3. Copy your Wii U's online files

1. On the Wii U, run [Dumpling](https://github.com/emiyl/dumpling), choose the option that dumps the files for using Cemu
   online, and pick your user.
2. From the dump's **Online Files** folder:
   - Copy `otp.bin` and `seeprom.bin` next to Cemu's `settings.xml` (**File > Open Cemu folder** shows where that is).
   - Copy the contents of your user's `mlc01` folder into Cemu's `mlc01` folder, merging with what is there.

Without these files Cemu can't go online and Miis don't draw.

## 4. Install the Mii face fix

Cemu 2.6 draws this game's Miis without faces. The server comes with a fix:

1. Copy `docs/cemu/SMM_MiiFaceFix` into Cemu's `graphicPacks` folder, so you have `graphicPacks/SMM_MiiFaceFix/rules.txt`.
2. In **Options > Graphic packs**, check that "Mii face fix" is on.

## 5. Connect Cemu to the server

**Close Cemu first.** Cemu rewrites its settings when it closes and would undo these changes.

1. Copy `data/network_services.xml` next to Cemu's `settings.xml`.
2. Match the account to the server, in a terminal next to the server program. Choose one:
   - **Use your dumped account** (it needs a network account name):
     ```
     smm-server account "<Cemu folder>/mlc01/usr/save/system/act/<id>/account.dat"
     ```
     This sets the account's player ID to the one the server assigns. The original is kept as `account.dat.bak`.
   - **Create a new account**:
     ```
     smm-server account new MyName "<Cemu folder>/mlc01"
     ```
     The name is 1 to 16 letters, digits, `-` or `_`. Start Cemu once with that `mlc01` folder before doing this.
3. Start Cemu, open **Options > General settings > Account**, pick the account, and set **Network Service** to **Custom**.

## 6. Play

Start Super Mario Maker and open **Course World** or the **100 Mario Challenge**. Levels download from the server when
you open them.

- The first lists are short while the pool fills. A level the archive never saved isn't available.
- Flags are a guess: the archive doesn't record where makers live, so the server uses each Mii's region.
- Levels you upload stay on your server.

## Troubleshooting

| Problem | Fix |
|---|---|
| Cemu log shows `Account response with error code 106` | The account's Network Service isn't **Custom**. Close Cemu and set it again. |
| `Account X expected, got Y` in the server log | The account's player ID doesn't match. Run `smm-server account <path to account.dat>` with Cemu closed. |
| The game can't connect | Allow TCP 8080 and 9000 and UDP 60000 and 60001 in the firewall, and check the address in the server window. |
| Miis have no faces | The face fix is missing or off (step 4). |
| Grey placeholder Miis with no names | The data folder is from an older server version. Update the server; it repairs the data on start. |
| The game crashes at start | Use Cemu 2.6, not a development build. |
| A level won't download | The archive never saved it. With `SMM_FETCH=0`, only levels already downloaded work. |
| You need more detail | Set `SMM_TRACE=1`, restart, and read the newest file in the `log` folder. |

## Good to know

- **No passwords.** Anyone on your network can log in to the server. Don't forward its ports on your router.
- **Backups.** Copy the `data` folder while the server is stopped, including `secrets.json`.
- **Same levels with friends.** See [cache.md](cache.md).

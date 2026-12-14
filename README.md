# WoWForge-CLI

WoWForge-CLI is a lightweight command line utility for Linux and macOS that tracks, installs, and upgrades World of Warcraft addons from CurseForge. It is a single binary that needs very little setup and no external dependencies.

## Installation
Currently pre-built binaries are available for download on the repository's [releases](https://github.com/m-triassi/wowforge-cli/releases) page. Simply download a release and follow the guidance below.

### Linux

Pick the correct file for your current distribution and architecture and download it. 

For example if you are on Ubuntu, download the `wowforge-cli_x.x.x_amd64.deb` file where `x.x.x` is the latest release version
and run the following:

```bash
sudo apt install ./wowforge-cli_x.x.x_amd64.deb
```

Once complete you may run `wowforge-cli` globally.

### MacOS 

`wowforge-cli` is distributed via [brew](https://brew.sh/), you can install the latest version of the application by adding the tap, and installing
the application.

```bash
brew tap m-triassi/public
brew install wowforge-cli
```

Once complete you may run `wowforge-cli` globally.

### NixOS (Nix Flakes)

`wowforge-cli` ships a flake, so no external package repository is required. You will need flakes enabled (`experimental-features = nix-command flakes`).

To try it out in a temporary shell without installing anything:

```bash
nix shell github:m-triassi/wowforge-cli
```

To install it permanently, add the flake as an input to your system `flake.nix`:

```nix
{
  inputs.wowforge-cli.url = "github:m-triassi/wowforge-cli";

  outputs = { self, nixpkgs, wowforge-cli, ... }: {
    nixosConfigurations.<host> = nixpkgs.lib.nixosSystem {
      modules = [ ./configuration.nix ];
      specialArgs = { inherit wowforge-cli; };
    };
  };
}
```

Then add it to your `configuration.nix` and rebuild with `sudo nixos-rebuild switch`:

```nix
{ pkgs, wowforge-cli, ... }:
{
  environment.systemPackages = [
    wowforge-cli.packages.${pkgs.system}.default
  ];
}
```

If you don't manage your system with a flake, you can install it imperatively into your user profile instead:

```bash
nix profile install github:m-triassi/wowforge-cli
```

Once complete you may run `wowforge-cli` globally.

### Set up
Before being able to use the application you **must** set the install path configuration value. This path specifies where 
to install addons to. If you are using Lutris or Wine this path should be mounted somewhere in your file system. 

With Lutris specifically you can right-click on the game and press "Browse Files" and it should open a file browser in 
the root of the wine environment. 

Make sure to get the path all the way down to the `.../interface/addons` directory. 
Once you've found the path use the `set` command to set the path:

```bash
wowforge-cli set --install "/path/to/Games/battlenet/drive_c/Program Files (x86)/World of Warcraft/_retail_/Interface/AddOns/"
```

If you play a version other than retail, also set your flavor so the right files are installed (`retail`, `classic`, `tbc`, `cata`, `mop`, or `forever`), then check the result:

```bash
wowforge-cli set --flavor classic
wowforge-cli doctor
```

## Usage

`wowforge-cli` follows [Homebrew](https://brew.sh/)'s command names, so `install`, `upgrade`, `outdated`, `list`, and `pin` do what a brew user expects. The commands from earlier releases (`add`, `update`, `remove`) still work as aliases.

Addons tracked by an earlier release carry over: the config file is converted to the new format the next time a command saves it, such as `install`, `upgrade`, or `pin`. Until those addons are upgraded or reinstalled, `list` and `outdated` show `unknown` as their installed version.

Addons are named by their CurseForge project ID, listed under "Project ID" in the "About Project" section of each addon's page. With an API key (see below), you can also use the addon's slug, the last part of its page URL: `details` for `https://www.curseforge.com/wow/addons/details`.

### Installing addons

```bash
wowforge-cli install 61284
wowforge-cli install details deadly-boss-mods   # by slug, needs an API key
```

Each addon is downloaded with a progress bar, unpacked into your AddOns folder, and tracked for upgrades. Addons that are already installed are skipped; use `upgrade` or `reinstall` for those.

### Upgrading addons

```bash
wowforge-cli upgrade             # every tracked addon except pinned ones
wowforge-cli upgrade 61284       # only this addon, even if it is pinned
wowforge-cli upgrade --dry-run   # show what would change
wowforge-cli outdated            # list addons with a newer file
```

`upgrade` checks every addon, lists what will change, downloads the new files, then installs them. It finishes with a summary such as `Upgraded 2, up to date 12, pinned 1, failed 0`. One failing addon does not stop the others.

Use `pin` to hold an addon at its installed version, and `unpin` to release it:

```bash
wowforge-cli pin 3358
wowforge-cli unpin 3358
```

### Listing and removing addons

```bash
wowforge-cli list                # ID, name, version, and pin state, sorted by name
wowforge-cli uninstall 61284     # delete the addon's folders and stop tracking it
wowforge-cli uninstall 61284 --keep-files   # stop tracking, leave the folders
wowforge-cli reinstall 61284     # download and install the newest file again
```

Folders that more than one tracked addon installed, such as a shared library like Ace3, are kept until the last addon using them is uninstalled.

### Finding addons

```bash
wowforge-cli search details                    # needs an API key
wowforge-cli search "boss mods" --flavor any --limit 5
wowforge-cli info details                      # needs an API key
wowforge-cli home 61284                        # open the addon's CurseForge page
```

`search` filters by your configured flavor unless you pass `--flavor <name>` or `--flavor any`.

### Moving your addons and keeping things tidy

```bash
wowforge-cli export addons.json   # save the tracked addons (ID, name, pinned) to a file
wowforge-cli import addons.json   # install them on another machine or game flavor
wowforge-cli doctor               # check your setup and suggest fixes
wowforge-cli cleanup              # delete downloads left by an interrupted run
```

`export` writes to standard output when no file is given. `import` installs every listed addon that is not already tracked, applies the pins, and prints a summary such as `Installed 12, already installed 3, failed 0`.

`doctor` checks the config file, the AddOns folder, the flavor, the API key, and the tracked addons. It reports each check as `ok`, `info`, `warn`, or `error` with a suggested fix, and exits with code 1 if any check is an error.

### Settings

```bash
wowforge-cli config                            # show settings, with the API key masked
wowforge-cli set --flavor classic              # retail, classic, tbc, cata, mop, or forever
wowforge-cli set --download-dir ~/Downloads    # where zips are kept while installing
```

Settings and tracked addons are saved in `~/.wowforge-cli.json`. Pass `--config <file>` to any command to use a different file.

### CurseForge API key

Installing, upgrading, listing, pinning, and removing addons need no key. `search`, `info`, `list --refresh`, installing by slug, and `home` for a slug you have not installed use the official CurseForge API, which needs a free key:

1. Sign in at the [CurseForge for Studios console](https://console.curseforge.com) and create an API key.
2. Save it:

   ```bash
   wowforge-cli set --api-key <key>
   ```

With a key set, `install` and `upgrade` also store CurseForge's own addon names, and `list --refresh` fetches them for addons you already track. Without a key, names come from each addon's TOC file.

### Commands and aliases

| Command | Aliases | Needs API key |
| --- | --- | --- |
| `install <id\|slug>...` | `add` | Only for slugs |
| `uninstall <id>...` | `remove`, `rm` | No |
| `upgrade [id...]` | `update` | No |
| `reinstall <id>...` | | No |
| `outdated` | | No |
| `list` | `ls` | Only for `--refresh` |
| `pin <id>...`, `unpin <id>...` | | No |
| `search <term>` | | Yes |
| `info <id\|slug>` | | Yes |
| `home <id\|slug>` | | Only for slugs you have not installed |
| `config` | | No |
| `doctor` | | No (checks the key when one is set) |
| `cleanup` | | No |
| `export [file]` | | No |
| `import <file>` | | No |
| `set` | | No |

Run `wowforge-cli <command> --help` for every flag.

### JSON output for scripts

`list`, `outdated`, `search`, and `info` accept `--json`. The output is plain JSON with no color, and its shape is stable:

- `list --json`: an array of tracked addons in ID order, each with `id`, `name`, `name_source`, `slug`, `file_id`, `file_name`, `version`, `file_date`, `folders`, and `pinned`.
- `outdated --json`: the same fields for each outdated addon, plus `latest_file_id`, `latest_version`, and `latest_file_name`.
- `search --json`: an array of addons with `id`, `name`, `slug`, `summary`, `website_url`, `authors`, `download_count`, `date_modified`, `flavors`, and `installed`.
- `info --json`: one addon with the `search` fields plus `installed_version` and `pinned`.

### Output

Output follows brew: steps start with `==>`, problems start with `Warning:` or `Error:`, and downloads show a live progress row on a terminal. Color is used only on a terminal; set `NO_COLOR=1` to turn it off. Any error exits with code 1.

## Contributing

Please see [CONTRIBUTING](https://github.com/m-triassi/wowforge-cli/blob/main/CONTRIBUTING.md) for details.

## License

The MIT License (MIT). Please see [License File](https://github.com/m-triassi/wowforge-cli/blob/main/LICENSE.md) for more information.

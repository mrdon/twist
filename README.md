# Twist - Trade Wars 2002 terminal client

A simple Trade Wars 2002 client that runs inside the terminal you already use. Play
directly against a game server, or point it at [TWX Proxy](https://github.com/TW2002/twxp)
and let TWX handle your scripts.

Classic TW2002 output is DOS-era ANSI: CP437 box-drawing characters, ANSI.SYS colors,
and 80-column wrapping. A plain `telnet` in a modern Linux terminal mangles it. Twist
rewrites that output on the fly so it renders the way it was meant to, while keeping
your terminal's own scrollback, selection, and font.

<img src="docs/twist-menu.png" alt="A TWGS game-selection menu with CP437 ANSI art, rendered by twist in a normal terminal" width="800">

<img src="docs/twist-demo.gif" alt="Logging into a TW2002 game with twist and warping between sectors" width="800">

## Install

Download from the [latest release](https://github.com/mrdon/twist/releases/latest):

- **Linux:** the single `twist_Linux_x86_64` / `twist_Linux_arm64` binary, or
  the Flatpak, which updates with `flatpak update`:
  `flatpak install --user https://mrdon.github.io/twist/twist.flatpakref`, then
  `flatpak run io.github.mrdon.twist host[:port]`
- **macOS:** `twist_Darwin_universal.dmg` (Intel and Apple Silicon); see the README inside
- **Windows:** `twist_Windows_x86_64.msi`, which adds `twist` to your `PATH`

## Usage

```bash
twist host[:port]     # port defaults to 23
```

```bash
twist localhost:2300           # through TWX Proxy (use whatever port it listens on)
twist twgs.example.com         # straight to a game server on port 23
```

Press **Ctrl-]** to disconnect.

**Terminal tips**
- Use a truecolor terminal (Konsole, GNOME Terminal, kitty, Ghostty, etc.) at least 80 columns wide.
- A VGA-style font such as *Px437 IBM VGA 8x16* from the
  [Ultimate Oldschool PC Font Pack](https://int10h.org/oldschool-pc-fonts/) looks best,
  but any font with box-drawing characters works.

### What it handles

- CP437 → UTF-8 (box drawing, blocks, and other DOS glyphs)
- ANSI colors mapped to the exact VGA palette, with bold rendered as bright (so your
  terminal theme can't recolor the game)
- ANSI.SYS behaviors: clear screen homes the cursor, immediate wrap at column 80
- Telnet negotiation (binary, echo, terminal type `ANSI`, 80x25 window size)

## Building

Requires Go 1.24+.

```bash
make build                     # builds bin/twist
make run ADDR=host[:port]      # build and connect
make test
make help                      # list all targets
```

## Experimental: full-screen TUI and built-in proxy

```bash
twist --tui [script.ts]
```

<img src="docs/2025-08-18_00-19.png" alt="The experimental full-screen TUI" width="800">

Twist also contains an experimental full-screen TUI with an embedded TWX-style proxy,
game-data capture into SQLite, a sector map, and a TWX script engine. **It is not
ready for real use and needs a lot more work.** Known gaps include:

- Roughly half of the TWX script command set is implemented, and several commands
  are placeholders, so most real TWX scripts won't run correctly.
- Game state isn't fully wired into scripts (e.g. the current sector), and event
  triggers don't fire.
- Many TUI menus are not implemented. The sector map requires Graphviz (`neato`).

If you want scripting today, use TWX Proxy and connect to it with the default client
above.

### tmux note (TUI only)

If the TUI jumps up and down inside tmux, run tmux with `TERM=xterm-256color`
or add `set -g default-terminal "xterm-256color"` to `~/.tmux.conf`.

## Credits

The experimental proxy and scripting engine are based on
[TWX Proxy](https://github.com/TW2002/twxp), the long-standing TW2002 helper.

## Contributing

1. Fork the repository
2. Create a feature branch
3. Add tests for new functionality
4. Ensure all tests pass with `make test`
5. Submit a pull request

## License

Licensed under the Apache License, Version 2.0. See the [LICENSE](LICENSE) file for details.

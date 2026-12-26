<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/brand/ase/badge/dark.png">
    <img src="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/brand/ase/badge/light.png" alt="Built by agents, harnessed by Agentic Software Engineers" width="100%">
  </picture>
</p>

<p align="center">
  <img src="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/projects/print-station/logo/mark/color.svg" alt="print-station logo" width="170">
</p>

<h1 align="center">print-station</h1>

<p align="center">
  <b>Open the page. Pick the file. Get the print.</b>
</p>

Print Station runs in your home network and shows what your printers are doing, with a picture of their camera. It keeps your sliced files, lists the ones on the printer, and shows each in 3D, layer by layer. A click starts the print, after a look at the bed. People open the page with one shared password. Programs use the same functions through an interface with a token.

## Install

On a computer with Linux that is always on, such as a small server or a Raspberry Pi with a 64-bit system:

```sh
curl -fsSL https://github.com/agentic-software-engineers/print-station/releases/latest/download/install.sh | sh
```

It checks the download, puts the program into `~/.local/bin`, and asks whether Print Station should run as a service. A service runs in the background and starts by itself with the computer, also while nobody is signed in. For that, it asks for the password of `sudo` once. Then open the address it prints, from any device in your home network. The page asks for the setup code that is printed too, a new password, and the IP address and access code of your printer.

The options go behind the command, for example `| sh -s -- --service --port 9000`:

| Option | Effect |
|---|---|
| `--service` | installs the service without asking |
| `--no-service` | installs only the program, which `print-station serve` starts |
| `--port 9000` | the port of the service, 8080 without it |
| `--version 1.0.0` | installs this version instead of the latest |

| Command | Effect |
|---|---|
| `print-station service status` | shows whether the service runs, the address, and the setup code until the setup is done |
| `print-station service install` | installs the service later, or gives it another port with `--port` |
| `print-station service remove` | removes the service and keeps the program |
| `print-station uninstall` | removes the service and the program |
| `journalctl --user -u print-station` | shows what the service says |

The settings and your files are in `~/.config/print-station`, which only its owner can read. They stay when you install another version or remove the program. `PRINT_STATION_HOME` names another folder. Keep the page inside your home network: it speaks plain HTTP.

To run it from the source instead, use `go run ./cmd/print-station serve`.

## Printers

| Company | Status | Camera | Files and printing |
|---|---|---|---|
| **Bambu Lab** | yes, tested with the A1 mini | A1 and P1 series | yes, needs a card in the printer |

Print Station reaches a Bambu Lab printer on the ports 990, 2024, 6000 and 8883. Set the printer to LAN only: in cloud mode it may show its status but take no commands. Newer firmware also needs the developer mode for that.

## Interface

Create a token in the settings of the page and send it along.

```sh
curl -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/printers
```

| Request | Answer |
|---|---|
| `GET /api/printers` | every printer with its status |
| `GET /api/printers/{id}` | one printer with its status |
| `GET /api/printers/{id}/camera` | a picture of the camera, as a JPEG |
| `GET /api/printers/{id}/files` | the sliced files on the storage of the printer |
| `POST /api/printers/{id}/files` with `{"path":"/dragon.gcode.3mf"}` | the file, copied from the printer to Print Station |
| `GET /api/printers/{id}/files/content?path=/dragon.gcode.3mf` | the file on the printer itself |
| `DELETE /api/printers/{id}/files?path=/dragon.gcode.3mf` | nothing, the file is gone from the printer |
| `POST /api/printers/{id}/pause` | nothing, the print is paused |
| `POST /api/printers/{id}/stop` | nothing, the print is over for good |
| `GET /api/files` | every sliced file with its plates |
| `POST /api/files?name=dragon.3mf` | the new file, whose content is the body of the request |
| `DELETE /api/files/{id}` | nothing, the file is gone |
| `GET /api/files/{id}/plates/{plate}/picture` | the picture of a plate, as a PNG |
| `GET /api/files/{id}/plates/{plate}/gcode` | the paths of a plate, as G-code |

```sh
curl -H "Authorization: Bearer $TOKEN" --data-binary @dragon.gcode.3mf "http://localhost:8080/api/files?name=dragon.gcode.3mf"
```

A token starts no print and goes on with none. Only a person on the page can do that, since someone has to see that the bed is empty.

## Languages

Every file in `internal/web/static/lang` is a language of the page. To add one, copy `en.json`, name it after the code of the language, and translate the texts.

## Made with

The page draws in 3D with [three.js](https://threejs.org) (MIT) and is set in [Geist](https://vercel.com/font) (OFL). Both are part of this repo with their licenses. After an update of three.js, `npm ci && npm run build` in `internal/web/three` makes its file anew.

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

Print Station is one simple page for the 3D printers at home. It runs in your home network and shows what they are doing, with a picture of their camera. It keeps your sliced files, lists the ones on the printer, and shows each in 3D, layer by layer. A click starts the print, after a look at the bed. People open the page with one shared password. Programs use an interface with a token.

## Install

On a computer with Linux that is always on, such as a small server or a Raspberry Pi with a 64-bit system:

```sh
curl -fsSL https://github.com/agentic-software-engineers/print-station/releases/latest/download/install.sh | sh
```

It checks the download, puts the program into `~/.local/bin`, and asks whether Print Station should run as a service. A service runs in the background and starts by itself with the computer, also while nobody is signed in. For that, it asks for the password of `sudo` once. Then open the address it prints. Only this computer can open the page, unless you add `--lan`: then every device in your home network can. The page asks for the setup code that is printed too, a new password, and the IP address and access code of your printer.

When it starts, Print Station asks GitHub once whether there is a newer version. The page then shows an icon beside the settings, which leads to the update. Prints go on during an update.

The options go behind the command, for example `| sh -s -- --service --port 9000`:

| Option | Effect |
|---|---|
| `--service` | installs the service without asking |
| `--no-service` | installs only the program, which `print-station serve` starts |
| `--port 9000` | the port of the service, 8080 without it |
| `--lan` | opens the page to the whole network instead of only this computer |
| `--version 1.0.0` | installs this version instead of the latest |

| Command | Effect |
|---|---|
| `print-station service status` | shows whether the service runs, the address, and the setup code until the setup is done |
| `print-station service install` | installs the service later, or changes it, for example with `--port`, `--lan` or `--lan=false` |
| `print-station service remove` | removes the service and keeps the program |
| `print-station uninstall` | removes the service and the program |
| `journalctl --user -u print-station` | shows what the service says |

The settings and your files are in `~/.config/print-station`, which only its owner can read. They stay when you install another version or remove the program. `PRINT_STATION_HOME` names another folder. Keep the page inside your home network.

The page only speaks HTTPS. When it starts for the first time, Print Station makes a certificate that it signs itself, and browsers warn about it once. `print-station serve` and `journalctl --user -u print-station` show its fingerprint to compare. Print Station makes a new one when the old one ends soon, or when the address of the computer has changed at a start. Browsers then warn again.

To use a certificate of your own, such as one of `mkcert`, run `print-station service install --cert cert.pem --key key.pem`.

To show Print Station inside another page, such as Shellflix, name its address: `print-station service install --embed https://localhost:8183`. Open both with the same name or IP address, since the browser does not send the sign-in along otherwise.

To run it from the source instead, use `go run ./cmd/print-station serve`, also with `--lan`.

## Printers

| Company | Status |
|---|---|
| **Bambu Lab** | yes, works with the A1 mini and the A2L |

## Interface

Create a token in the settings of the page and send it along.

```sh
curl --cacert ~/.config/print-station/cert.pem -H "Authorization: Bearer $TOKEN" https://localhost:8080/api/printers
```

| Request | Answer |
|---|---|
| `GET /api/printers` | every printer with its status |
| `GET /api/printers/{id}` | one printer with its status |
| `GET /api/printers/{id}/camera` | a picture of the camera, as a JPEG |
| `GET /api/printers/{id}/files` | the sliced files on the storage of the printer |
| `POST /api/printers/{id}/files` with `{"path":"/dragon.gcode.3mf"}` | the file, copied from the printer to Print Station |
| `GET /api/printers/{id}/files/content?path=/dragon.gcode.3mf` | the file on the printer itself |
| `POST /api/printers/{id}/send` with `{"file":"ID"}` | nothing, the file of Print Station is on the printer and does not print |
| `GET /api/printers/{id}/space` | the free bytes of the storage, if the printer tells |
| `DELETE /api/printers/{id}/files?path=/dragon.gcode.3mf` | nothing, the file is gone from the printer |
| `GET /api/prints` | the prints started from Print Station, the latest first |
| `POST /api/printers/{id}/pause` | nothing, the print is paused |
| `POST /api/printers/{id}/stop` | nothing, the print is over for good |
| `POST /api/printers/{id}/light` with `{"on":true}` | nothing, the light is on, or off with `false` |
| `GET /api/files` | every sliced file with its plates |
| `POST /api/files?name=dragon.3mf` | the new file, whose content is the body of the request |
| `DELETE /api/files/{id}` | nothing, the file is gone |
| `GET /api/files/{id}/plates/{plate}/picture` | the picture of a plate, as a PNG |
| `GET /api/files/{id}/plates/{plate}/filaments` | the filaments of a plate, with their material, color and weight |
| `GET /api/files/{id}/plates/{plate}/gcode` | the paths of a plate, as G-code |

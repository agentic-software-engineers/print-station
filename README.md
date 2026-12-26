<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/brand/ase/badge/dark.png">
    <img src="https://raw.githubusercontent.com/agentic-software-engineers/artwork/main/brand/ase/badge/light.png" alt="Built by agents, harnessed by Agentic Software Engineers" width="100%">
  </picture>
</p>

<p align="center">
  <img src="internal/web/static/mark.svg" alt="print-station logo" width="170">
</p>

<h1 align="center">print-station</h1>

<p align="center">
  <b>One simple page for the 3D printers at home.</b>
</p>

Print Station runs in your home network and shows what your printers are doing, with a picture of their camera. People open the page with one shared password. Programs use the same functions through an interface with a token.

## Start

```sh
go run ./cmd/print-station serve
```

Open `http://localhost:8080` and follow the page. It asks for the setup code from the terminal, a new password, and the IP address and access code of your printer.

The settings are in `~/.config/print-station/config.json`, which only its owner can read. `PRINT_STATION_HOME` names another folder. Keep the page inside your home network: it speaks plain HTTP.

## Printers

| Company | Status | Camera |
|---|---|---|
| **Bambu Lab** (tested with the A1 mini) | yes | A1 and P1 series |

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

## Languages

Every file in `internal/web/static/lang` is a language of the page. To add one, copy `en.json`, name it after the code of the language, and translate the texts.

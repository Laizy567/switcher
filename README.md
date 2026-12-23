# Switcher

[Русский](#русский) · [English](#english)

## Русский

**Интернет пропал в основной сети, и компьютер сам переходит на запасную.** Когда основная снова заработает, Switcher вернёт всё обратно. Для Windows, Linux и роутеров с OpenWrt.

![Монитор: Ethernet пропал, работает Wi-Fi](docs/images/monitor-ru.png)

### Что умеет

- Следит за любым числом сетей и держит их по порядку: кабель, Wi-Fi, телефон в режиме модема.
- Уходит с сети, когда в ней нет интернета, а по желанию и при плохой связи: большая задержка, скачки или потери.
- Проверяет связь через TCP, ping, DNS, HTTP и HTTPS.
- Показывает пакеты, как Wireshark: список, разбор по слоям, байты и фильтры.
- Ведёт журнал: когда сеть пропала, куда переключились, какие были адреса.
- В Windows живёт в значке у часов, настраивается в окне, может запускаться вместе с системой.
- Говорит по-русски и по-английски.

![Окно настроек](docs/images/settings-ru.png)

### Скачать

Готовые файлы лежат на странице [Releases](../../releases/latest).

| Система | Файл |
|---|---|
| Windows 10 и 11, 64 бита | `switcher-setup.exe` |
| Linux x86-64 | `switcher-linux-amd64.tar`, инструкция внутри |
| Роутер с OpenWrt | `switcher-openwrt-…`, см. [инструкцию](docs/manual.md#роутер-openwrt) |

**Windows:** откройте установщик, нажмите «Установить», отметьте свои сети и нажмите «Сохранить». Если появится синее окно «Система Windows защитила ваш компьютер», нажмите «Подробнее» и «Выполнить в любом случае»: у программы нет платной цифровой подписи.

Запасная сеть должна быть подключена заранее. Все настройки, клавиши и фильтры описаны в [инструкции](docs/manual.md).

### Ограничения

- Переключается только IPv4.
- Звонок, игра или загрузка в момент переключения оборвутся.
- На запасной сети трафик идёт мимо VPN.
- Проверки тратят около 80 МБ в сутки на основной сети и 8 МБ на каждой запасной.
- Чтобы видеть все пакеты в Windows, нужен [Npcap](https://npcap.com).

### Собрать самому

Нужен [Go](https://go.dev/dl/) 1.25 или новее. Библиотеки уже лежат в папке `third_party`, интернет не нужен.

```sh
go run ./tools/build
```

Всё появится в папке `dist`. Проверить код: `go test .`

## English

**When the main network loses the internet, the computer moves to a backup one by itself.** Once the main network recovers, Switcher returns to it. For Windows, Linux and OpenWrt routers.

![The monitor: Ethernet is down, Wi-Fi is in use](docs/images/monitor-en.png)

### Features

- Watches any number of networks in order of priority: cable, Wi-Fi, a phone as a modem.
- Leaves a network without internet and, if you wish, one with a poor connection: high latency, jitter or loss.
- Checks the connection with TCP, ping, DNS, HTTP and HTTPS.
- Shows packets like Wireshark: a list, details by layer, bytes and filters.
- Keeps a log: when a network failed, where traffic moved, which addresses were in use.
- On Windows it lives in an icon near the clock, has a settings window and can start with the system.
- Speaks Russian and English.

![The settings window](docs/images/settings-en.png)

### Download

Ready files are on the [Releases](../../releases/latest) page.

| System | File |
|---|---|
| Windows 10 and 11, 64-bit | `switcher-setup.exe` |
| Linux x86-64 | `switcher-linux-amd64.tar`, instructions inside |
| OpenWrt router | `switcher-openwrt-…`, see the [manual](docs/manual.md#english) |

**Windows:** open the installer, press Install, tick your networks and press Save. If a blue SmartScreen window appears, choose "More info" and "Run anyway": the program has no paid digital signature.

The backup network must already be connected. The [manual](docs/manual.md#english) covers the settings, keys and filters.

### Limits

- IPv4 only.
- A call, a game or a download breaks at the moment of switching.
- On a backup network traffic goes past a VPN.
- The checks take about 80 MB a day on the main network and 8 MB on each spare one.
- To see every packet on Windows you need [Npcap](https://npcap.com).

### Build it yourself

You need [Go](https://go.dev/dl/) 1.25 or newer. The libraries are already in `third_party`, so no internet is needed.

```sh
go run ./tools/build
```

Everything appears in the `dist` folder. To test the code: `go test .`

---

Switcher uses the Go standard library, `golang.org/x/sys` and `golang.org/x/term`: see [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).

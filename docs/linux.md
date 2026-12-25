# Switcher 2.3.0 для Linux / for Linux

[Русский](#русский) · [English](#english)

## Русский

Следит за сетями по вашему списку. Если в основной пропал интернет, переводит трафик на следующую, а когда основная восстановилась, возвращает обратно.

Нужны 64-битный компьютер с Linux (x86-64), команда `ip` (есть почти везде) и права root. Устанавливать больше ничего не надо: вся программа в одном файле. Значка и окна настроек в Linux нет, настройки хранятся в файле.

**Важно:** второй кабель, USB-модем и телефон в режиме модема должны быть подключены заранее. К другому роутеру по Wi-Fi программа подключается сама.

### Несколько роутеров

Если роутер, к которому подключён Wi-Fi, выключился или остался без интернета, программа подключает компьютер ко второму, потом к третьему и дальше. Для этого нужен NetworkManager (есть в Ubuntu, Fedora, Debian с рабочим столом). Один раз подключитесь к каждому роутеру обычным способом, чтобы система запомнила пароль.

Без списка берутся все запомненные сети с паролем, сначала с самым сильным сигналом. Свой порядок:

```json
"routers": [
  { "name": "Home" },
  { "name": "Home-2" },
  { "name": "Cafe", "off": true }
],
```

Имена покажет `./switcher -list`. Если у двух роутеров одинаковое имя сети, программа их не различает.

### Попробовать

```sh
tar -xf switcher-linux-amd64.tar
cd switcher-linux-amd64
sudo ./switcher
```

Первый запуск создаст рядом файл `switcher.json` с подключёнными сетями и откроет монитор. Выход: клавиша `Q`, маршруты при этом вернутся на место.

Кабель, USB-модем и телефон в режиме модема программа подхватывает сама, как только они подключились. Кабель встаёт перед Wi-Fi, а USB в конец списка, потому что мобильный трафик может быть платным. Порты всегда видны в мониторе: `inactive`, если ничего не подключено, `active` и пинг, если подключено.

Чтобы изменить список или порядок, откройте файл (`sudo nano switcher.json`). Верхняя сеть основная, а сеть с `"off": true` не используется:

```json
"networks": [
  { "interface": "eth0" },
  { "interface": "wlan0" }
],
```

Имена своих сетей покажет `./switcher -list`. Если подключённых сетей не нашлось, программа перечислит их все с `"off": true`: уберите эту пометку у нужных и запустите `sudo ./switcher` ещё раз.

### Поставить насовсем

```sh
sudo install -m 755 switcher /usr/local/bin/switcher
sudo cp switcher.json /etc/switcher.json
sudo nano /etc/switcher.json
sudo cp switcher.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now switcher
```

В `/etc/switcher.json` поставьте `"log_file": "/var/log/switcher.log"`, иначе журнал ляжет в `/etc`.

| Что нужно | Команда |
|---|---|
| посмотреть, работает ли | `systemctl status switcher` |
| читать журнал | `journalctl -u switcher -f` |
| применить новые настройки | `sudo systemctl restart switcher` |
| отключить запуск вместе с системой | `sudo systemctl disable --now switcher` |
| открыть монитор | `sudo systemctl stop switcher`, затем `sudo /usr/local/bin/switcher -config /etc/switcher.json` |

Одновременно работает только одна копия, поэтому перед монитором службу надо остановить. После монитора включите её: `sudo systemctl start switcher`.

Удалить программу:

```sh
sudo systemctl disable --now switcher
sudo rm /etc/systemd/system/switcher.service /usr/local/bin/switcher /etc/switcher.json
```

### Клавиши монитора

| Клавиша | Что делает |
|---|---|
| `Q` / `L` | выход / язык |
| `B` / `A` | следующая сеть вручную / автоматически |
| `F` или `/` | фильтр: `tcp`, `!arp`, `dns \|\| icmp`, `ip.addr == 1.1.1.1`, `tcp.port == 443 && !tls` или любое слово |
| `E` | только события switcher |
| `Пробел` | пауза захвата |
| `Tab`, `Enter`, стрелки | перейти к разбору пакета, открыть слой, листать |
| `End` | следить за новыми пакетами |

### Главные настройки

| Имя | Что задаёт |
|---|---|
| `language` | `ru` или `en` |
| `networks` | сети по порядку: `interface`, `gateway` (пусто: определяется сам), `off` |
| `targets` | адреса для проверки: `1.1.1.1:443`, `ping://1.1.1.1`, `dns://8.8.8.8/ya.ru`, `http://…`, `https://…` |
| `interval_sec`, `idle_interval_sec` | как часто проверять основную и запасные сети |
| `auto_wired` | `false`, чтобы не подхватывать Ethernet и USB |
| `fail_count`, `restore_count` | сколько неудач подряд до переключения и удач до возврата |
| `max_latency_ms`, `max_jitter_ms`, `max_loss_percent` | при какой связи уходить на другую сеть, `0` выключает |
| `router_switch` | `false`, чтобы не искать другой роутер |

Полный пример в `config.example.json`. Проверки тратят около 80 МБ в сутки на основной сети и 8 МБ на каждой запасной.

### Ограничения

* Переключается только IPv4.
* Открытые соединения (звонок, игра, загрузка) при переключении оборвутся.
* На запасной сети трафик идёт мимо VPN.
* DNS провайдера основной сети может не отвечать через запасную: пропишите 1.1.1.1 или 8.8.8.8.

## English

Watches the networks in your list. When the main one loses the internet, traffic moves to the next one, and returns once the main one recovers.

It needs a 64-bit (x86-64) Linux computer, the `ip` command (almost always there) and root rights. The whole program is one file. There is no icon and no settings window on Linux: the settings are in a file.

**Important:** a second cable, a USB modem or a phone used as a modem must already be connected. The program connects to another Wi-Fi router by itself.

**Several routers:** when the router in use is switched off or loses the internet, the program connects to the second one, then to the third and so on. This needs NetworkManager. Connect to each router once in the usual way, so that the system remembers its password. Without a list every remembered network with a password is used, the strongest first; for your own order add `"routers": [{ "name": "Home" }, { "name": "Home-2" }, { "name": "Cafe", "off": true }]`. `./switcher -list` shows the names. `"router_switch": false` turns this off; `router_return_min` tells after how many minutes to try the previous router again, 0 means never. Two routers with the same network name are not told apart.

### Try it

```sh
tar -xf switcher-linux-amd64.tar
cd switcher-linux-amd64
sudo ./switcher
```

The first start creates `switcher.json` with the connected networks and opens the monitor; `Q` quits and puts the routes back. Set `"language": "en"` in the file for English.

A cable, a USB modem or a phone used as a modem joins by itself as soon as it is connected. A cable goes before Wi-Fi, and USB goes last because mobile traffic may cost money. The monitor always shows the ports: `inactive` when nothing is plugged in, `active` and the ping when something is. Set `"auto_wired": false` to turn this off.

To change the list or the order, edit `networks`: the top one is the main one, and a network with `"off": true` is not used. `./switcher -list` shows the names. If no connected network was found, all of them are listed with `"off": true`: remove it from the ones you need and start again.

### Install it

```sh
sudo install -m 755 switcher /usr/local/bin/switcher
sudo cp switcher.json /etc/switcher.json
sudo nano /etc/switcher.json
sudo cp switcher.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now switcher
```

Set `"log_file": "/var/log/switcher.log"` in `/etc/switcher.json`, or the log will be in `/etc`.

| What | Command |
|---|---|
| is it working | `systemctl status switcher` |
| read the log | `journalctl -u switcher -f` |
| apply new settings | `sudo systemctl restart switcher` |
| do not start with the system | `sudo systemctl disable --now switcher` |
| open the monitor | `sudo systemctl stop switcher`, then `sudo /usr/local/bin/switcher -config /etc/switcher.json` |

Only one copy works at a time, so stop the service before the monitor and start it again afterwards: `sudo systemctl start switcher`.

To remove the program:

```sh
sudo systemctl disable --now switcher
sudo rm /etc/systemd/system/switcher.service /usr/local/bin/switcher /etc/switcher.json
```

**Monitor keys:** `Q` quit, `L` language, `B` next network by hand, `A` auto, `F` filter, `E` events only, `Space` pause, `Tab` next pane, `Enter` open or close a layer, `End` follow.

**Limits:** IPv4 only; open connections drop on switching; on a backup network traffic goes past a VPN. The checks take about 80 MB a day on the main network and 8 MB on each spare one.

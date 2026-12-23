# Switcher

**Программа, которая сама переключает компьютер на запасной интернет, когда основной пропал.**

[Русский](#русский) · [English](#english) · [Скачать / Download](../../releases/latest)

![Монитор Switcher: Ethernet пропал, работает Wi-Fi](docs/images/monitor-ru.png)

## Русский

### О чём эта программа

У провайдера авария, интернет по кабелю пропал. Обычно в такой момент вы сами замечаете проблему, переключаетесь на Wi-Fi или телефон, а потом вспоминаете, что пора вернуться обратно.

Switcher делает это за вас. Он постоянно проверяет, есть ли интернет в каждой вашей сети. Пропал в основной: через несколько секунд компьютер уже работает через запасную. Основная ожила: Switcher возвращается на неё.

### Для чего она нужна

| Ситуация | Что даёт Switcher |
|---|---|
| Вы работаете или учитесь из дома | авария у провайдера не оставит вас без связи |
| Компьютер работает без присмотра | он сам вернётся в интернет, даже если рядом никого нет |
| Кабель подключён, но сайты не открываются | Switcher проверяет сам интернет, а не только кабель, и уходит с такой сети |
| Интернет есть, но очень медленный | может уйти на другую сеть при большой задержке или потерях |
| Интернет часто пропадает, а провайдер не верит | в журнале записано, когда пропала связь и когда вернулась |

Нужны хотя бы **две сети**: например, кабель и Wi-Fi от другого провайдера или телефон в режиме модема. Обе должны быть подключены заранее.

### Как это работает

```
1. Ethernet   нет интернета
2. Wi-Fi      есть связь      ◄── трафик идёт сюда
3. Телефон    есть связь          ждёт своей очереди
```

1. Вы отмечаете сети и ставите их по порядку: верхняя основная, остальные запасные.
2. Раз в секунду Switcher проверяет основную сеть, а запасные реже, чтобы не тратить их трафик.
3. После трёх неудач подряд он направляет трафик в следующую рабочую сеть. Если выдернули кабель, сразу.
4. Когда основная сеть снова стабильно отвечает, возвращает трафик на неё.

Настройки ваших сетей программа не меняет: она добавляет два временных маршрута и убирает их, когда они больше не нужны.

### Скачать

| Система | Файл |
|---|---|
| Windows 10 и 11 (64 бита), с установкой | [switcher-setup.exe](../../releases/latest/download/switcher-setup.exe) |
| Windows 10 и 11 (64 бита), без установки | [switcher-windows.zip](../../releases/latest/download/switcher-windows.zip) |
| Linux x86-64 | [switcher-linux-amd64.tar](../../releases/latest/download/switcher-linux-amd64.tar), инструкция внутри |
| Роутер с OpenWrt | [файлы `switcher-openwrt-…`](../../releases/latest) и [инструкция](docs/manual.md#роутер-openwrt) |

### Запустить в Windows

1. Откройте `switcher-setup.exe` и нажмите «Установить». Или распакуйте `switcher-windows.zip` и откройте `switcher.exe`.
2. На вопрос Windows о правах ответьте «Да»: без них нельзя менять маршруты.
3. Отметьте свои сети, расставьте их стрелками ▲ ▼ и нажмите «Сохранить».

Дальше Switcher работает сам и живёт в значке у часов: зелёный значит, что работает основная сеть, оранжевый запасная, красный, что интернета нет нигде.

![Окно настроек Switcher](docs/images/settings-ru.png)

**Не открывается?**
- Синее окно «Система Windows защитила ваш компьютер»: нажмите «Подробнее» → «Выполнить в любом случае». У программы нет платной цифровой подписи.
- Не появляется ничего: нажмите на файл правой кнопкой → «Свойства» → «Разблокировать» → «ОК» и откройте снова. Не помогло: возьмите `switcher-windows.zip`.

### Что ещё умеет

- **Монитор в духе Wireshark:** список пакетов, разбор по слоям, байты и фильтры.
- **Проверки на выбор:** TCP, ping, DNS, HTTP и HTTPS, свои адреса и интервалы.
- **Журнал:** сбои, переключения и смена адресов с точным временем.
- **Свои команды** при сбое и при возврате.
- **Автозапуск** вместе с Windows, включается галочкой.
- **Русский и английский** язык.

### Что важно знать

- Переключается только IPv4.
- Звонок, игра или загрузка в момент переключения прервутся.
- На запасной сети трафик идёт мимо VPN.
- Проверки тратят около 80 МБ в сутки на основной сети и 8 МБ на каждой запасной. Если трафик платный, увеличьте интервалы.
- Чтобы видеть все пакеты в Windows, нужен [Npcap](https://npcap.com). Для переключения он не нужен.
- На настоящем роутере программа ещё не проверялась.

**Ваши данные** остаются у вас: программа никуда их не отправляет. Она только обращается к адресам, которыми проверяет интернет. Пакеты из монитора хранятся в памяти и на диск не пишутся.

### Подробнее

- [Полная инструкция](docs/manual.md): все настройки, клавиши и фильтры
- [Установка в Linux](docs/linux.md)

### Собрать самому

Программа написана на [Go](https://go.dev/dl/), нужна версия 1.25 или новее. Библиотеки уже лежат в папке `third_party`.

```sh
go run ./tools/build   # всё появится в папке dist
go test .              # проверить код
```

---

## English

**A program that moves your computer to a backup internet connection when the main one fails.**

### What it is

Your provider has an outage and the cable internet is gone. Normally you notice it yourself, switch to Wi-Fi or your phone, and later remember to switch back.

Switcher does this for you. It keeps checking whether each of your networks has internet. When the main one fails, the computer is on a backup within seconds. When the main one recovers, Switcher returns to it.

### What it is for

| Situation | What Switcher does |
|---|---|
| You work or study from home | an outage does not leave you offline |
| A computer runs unattended | it gets back online even when nobody is around |
| The cable is plugged in, but sites do not open | Switcher checks the internet itself, not just the cable, and leaves such a network |
| The internet works, but very slowly | it can move to another network when latency or loss is high |
| The connection keeps dropping and the provider does not believe you | the log shows when it was lost and when it came back |

You need at least **two networks**, such as a cable and Wi-Fi from another provider, or a phone as a modem. Both must already be connected.

### How it works

1. You tick your networks and put them in order: the top one is the main network, the rest are backups.
2. Switcher checks the main network every second and the spare ones less often, to save their traffic.
3. After three failures in a row it leads traffic to the next working network. If a cable is unplugged, at once.
4. When the main network answers steadily again, traffic returns to it.

It does not change the settings of your networks: it adds two temporary routes and removes them when they are no longer needed.

![The monitor: Ethernet is down, Wi-Fi is in use](docs/images/monitor-en.png)

### Download

| System | File |
|---|---|
| Windows 10 and 11 (64-bit), installer | [switcher-setup.exe](../../releases/latest/download/switcher-setup.exe) |
| Windows 10 and 11 (64-bit), no installation | [switcher-windows.zip](../../releases/latest/download/switcher-windows.zip) |
| Linux x86-64 | [switcher-linux-amd64.tar](../../releases/latest/download/switcher-linux-amd64.tar), instructions inside |
| OpenWrt router | [the `switcher-openwrt-…` files](../../releases/latest) and the [manual](docs/manual.md#english) |

### Start it on Windows

1. Open `switcher-setup.exe` and press Install. Or unpack `switcher-windows.zip` and open `switcher.exe`.
2. Answer Yes when Windows asks about administrator rights: routes cannot be changed without them.
3. Tick your networks, order them with the ▲ ▼ arrows and press Save.

From then on Switcher works by itself in the icon near the clock: green means the main network, orange a backup one, red no internet anywhere.

![The settings window](docs/images/settings-en.png)

**It does not open?**
- A blue SmartScreen window: choose "More info" → "Run anyway". The program has no paid digital signature.
- Nothing appears at all: right-click the file → Properties → Unblock → OK, and open it again. If that does not help, take `switcher-windows.zip`.

### More features

- **A Wireshark-like monitor:** a packet list, details by layer, bytes and filters.
- **A choice of checks:** TCP, ping, DNS, HTTP and HTTPS, your own addresses and intervals.
- **A log:** failures, switches and address changes with exact times.
- **Your own commands** on failure and on return.
- **Autostart** with Windows, turned on by a tick.
- **Russian and English.**

### Good to know

- IPv4 only.
- A call, a game or a download breaks at the moment of switching.
- On a backup network traffic goes past a VPN.
- The checks take about 80 MB a day on the main network and 8 MB on each spare one. If traffic is paid, increase the intervals.
- To see every packet on Windows you need [Npcap](https://npcap.com). Switching works without it.
- It has not been tested on a real router yet.

**Your data** stays with you: the program does not send it anywhere. It only contacts the addresses it uses to check the internet. Packets in the monitor stay in memory and are never written to disk.

### More

- [Manual](docs/manual.md#english): settings, keys and filters
- [Installing on Linux](docs/linux.md)

### Build it yourself

The program is written in [Go](https://go.dev/dl/), version 1.25 or newer. The libraries are already in `third_party`.

```sh
go run ./tools/build   # everything appears in the dist folder
go test .              # test the code
```

---

Switcher uses the Go standard library, `golang.org/x/sys` and `golang.org/x/term`: see [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).

# Switcher

**Программа, которая сама переключает компьютер на запасной интернет, когда основной пропал.**

Windows · Linux · OpenWrt · бесплатно, без рекламы и регистрации

[Русский](#русский) · [English](#english) · [Скачать / Download](../../releases/latest)

![Монитор Switcher: Ethernet пропал, работает Wi-Fi](docs/images/monitor-ru.png)

## Русский

[Для чего](#для-чего-она-нужна) · [Как работает](#как-это-работает) · [Скачать](#скачать) · [Запустить](#запустить-в-windows) · [Настройки](#что-можно-настроить) · [Монитор](#монитор) · [Безопасность](#безопасность-и-ваши-данные) · [Вопросы](#вопросы-и-ответы)

### О чём эта программа

У провайдера авария, интернет по кабелю пропал. Обычно в такой момент вы сами замечаете проблему, переключаетесь на Wi-Fi или телефон, а потом вспоминаете, что пора вернуться обратно.

Switcher делает это за вас. Он постоянно проверяет, есть ли интернет в каждой вашей сети. Пропал в основной: через несколько секунд компьютер уже работает через запасную. Основная ожила: Switcher возвращается на неё.

**Кабель и USB он замечает сам.** Подключили Ethernet, USB-модем или телефон в режиме модема, и Switcher сразу начинает следить за этой сетью, ничего настраивать не нужно.

**Роутеров несколько? Перейдёт и между ними.** Если роутер, к которому подключён Wi-Fi, выключился или остался без интернета, Switcher сам подключит компьютер ко второму, а если не поможет, к третьему. Пароли он берёт те, что уже помнит Windows.

![Вкладка «Роутеры»: какие использовать и в каком порядке](docs/images/routers-ru.png)

### Для чего она нужна

| Ситуация | Что даёт Switcher |
|---|---|
| Вы работаете или учитесь из дома | авария у провайдера не оставит вас без связи |
| Дома или в офисе два-три роутера | если один отказал, компьютер сам подключится к следующему |
| Отключают свет, и роутер гаснет | ноутбук на батарее сам перейдёт на телефон или на роутер, который ещё работает |
| Компьютер работает без присмотра | он сам вернётся в интернет, даже если рядом никого нет |
| Кабель подключён, но сайты не открываются | Switcher проверяет сам интернет, а не только кабель, и уходит с такой сети |
| Интернет есть, но очень медленный | может уйти на другую сеть при большой задержке или потерях |
| Интернет часто пропадает, а провайдер не верит | в журнале записано, когда пропала связь и когда вернулась |

Нужны хотя бы **две сети**: например, кабель и Wi-Fi от другого провайдера, телефон в режиме модема или два роутера с Wi-Fi. К каждому роутеру нужно один раз подключиться обычным способом, чтобы система запомнила пароль.

### Как это работает

```
1. Ethernet   active (нет интернета)
2. Wi-Fi      active (пинг 23 мс)     ◄── трафик идёт сюда
3. Телефон    active (пинг 48 мс)         ждёт своей очереди
```

1. Есть список сетей по порядку: верхняя основная, остальные запасные. Кабель встаёт перед Wi-Fi, а USB в конец, потому что мобильный трафик может быть платным. Порядок можно поменять.
2. Раз в секунду Switcher проверяет основную сеть, а запасные реже, чтобы не тратить их трафик.
3. После трёх неудач подряд он направляет трафик в следующую рабочую сеть. Если выдернули кабель, сразу.
4. Когда основная сеть ответила десять раз подряд, возвращает трафик на неё. Так программа не скачет туда-сюда, если интернет то появляется, то пропадает.
5. Если отказал роутер Wi-Fi, а лучшей сети нет, подключается к следующему роутеру. Это занимает несколько секунд.
6. На прежний роутер пробует вернуться через 10 минут, и только когда интернетом почти не пользуются, чтобы не оборвать вам фильм или звонок.

**Как программа понимает, что интернет есть.** Она не верит надписи «Подключено», а открывает короткое соединение с надёжными адресами: `1.1.1.1`, `8.8.8.8` и `9.9.9.9`. Ответил хотя бы один: интернет есть. Молчат все три: его нет, даже если кабель вставлен, а Wi-Fi показывает полный сигнал.

**Что меняется в системе.** Настройки ваших сетей программа не трогает. Она добавляет два временных маршрута, то есть подсказку системе, через какую сеть идти, и убирает их, когда они больше не нужны.

### Пример из жизни

Дома кабель от одного провайдера, Wi-Fi от другого, а рядом лежит телефон с мобильным интернетом.

| Что случилось | Что сделал Switcher |
|---|---|
| Всё работает | компьютер идёт через кабель, значок у часов зелёный |
| У первого провайдера авария, кабель на месте | через несколько секунд интернет идёт через Wi-Fi, значок оранжевый, у часов сообщение |
| Роутер Wi-Fi тоже завис | подключается ко второму роутеру, если он есть, или уходит на телефон, подключённый по USB |
| Первый провайдер всё починил | возвращается на кабель, значок снова зелёный |

Всё это останется в журнале. Он выглядит так (адреса сетей здесь убраны):

```
2026-12-23 20:14:09  FAIL    Ethernet  Нет связи с интернетом
2026-12-23 20:14:09  SWITCH  Wi-Fi     ПЕРЕКЛЮЧЕНО НА РЕЗЕРВНУЮ СЕТЬ: Wi-Fi (нет интернета)
2026-12-23 21:02:31  OK      Ethernet  Интернет доступен
2026-12-23 21:02:31  SWITCH  Ethernet  Работает основная сеть: Ethernet
```

### Скачать

| Система | Файл |
|---|---|
| Windows 10 и 11 (64 бита), с установкой | [switcher-setup.exe](../../releases/latest/download/switcher-setup.exe) |
| Windows 10 и 11 (64 бита), без установки | [switcher-windows.zip](../../releases/latest/download/switcher-windows.zip) |
| Linux x86-64 | [switcher-linux-amd64.tar](../../releases/latest/download/switcher-linux-amd64.tar), инструкция внутри |
| Роутер с OpenWrt | [файлы `switcher-openwrt-…`](../../releases/latest) и [инструкция](docs/manual.md#роутер-openwrt) |

Больше ничего ставить не нужно: вся программа в одном файле.

### Запустить в Windows

1. Откройте `switcher-setup.exe` и нажмите «Установить». Или распакуйте `switcher-windows.zip` и откройте `switcher.exe`.
2. На вопрос Windows о правах ответьте «Да»: без них нельзя менять маршруты.
3. Откроется окно настроек, а Switcher уже следит за подключёнными сетями. Если порядок вас устраивает, просто закройте окно. Если нет, расставьте сети стрелками ▲ ▼ и нажмите «Сохранить».

Дальше Switcher работает сам и живёт в значке у часов:

| Значок | Что значит |
|---|---|
| 🟢 зелёный | работает основная сеть |
| 🟠 оранжевый | работает запасная сеть, или связь плохая |
| 🔴 красный | интернета нет нигде, или сети не выбраны |
| 🔵 синий | идёт первая проверка |

Щелчок по значку открывает монитор, правая кнопка открывает меню: настройки, выбор сети вручную, автозапуск, выход.

![Окно настроек Switcher](docs/images/settings-ru.png)

**Хотите убедиться, что всё работает?** Подключите две сети и выньте интернет-кабель. Через несколько секунд появится сообщение, а сайты продолжат открываться.

**Не открывается?**
- Синее окно «Система Windows защитила ваш компьютер»: нажмите «Подробнее» → «Выполнить в любом случае». У программы нет платной цифровой подписи.
- Не появляется ничего: нажмите на файл правой кнопкой → «Свойства» → «Разблокировать» → «ОК» и откройте снова. Не помогло: возьмите `switcher-windows.zip`.

### Что можно настроить

Ничего настраивать не обязательно, но можно почти всё. У каждой настройки в окне есть объяснение простыми словами.

| Вкладка | Что там |
|---|---|
| **Сети** | какие сети использовать и в каком порядке, пинг, адрес и скорость каждой |
| **Роутеры** | к каким роутерам Wi-Fi переходить, какой пробовать вторым, какой третьим, а какой не трогать |
| **Проверка связи** | какие адреса проверять, как часто и сколько ждать ответа. Есть TCP, ping, DNS, HTTP и HTTPS |
| **Переключение** | когда уходить с медленной сети, возвращаться ли на основную, свои команды при сбое и при возврате |
| **Программа** | запуск вместе с Windows, сообщения у часов, журнал, язык: русский или английский |

### Монитор

Окно в духе Wireshark: видно, что сейчас происходит в ваших сетях.

- Сверху все сети: состояние, пинг, потери, скорость и адреса. Порты Ethernet и USB видны всегда. Ничего не подключено: `inactive`. Подключено: `active` и пинг.
- Ниже список пакетов: кто, куда, по какому протоколу. Программа понимает ARP, IPv4, IPv6, ICMP, TCP, UDP, DNS, DHCP, HTTP, TLS, QUIC и другие.
- Выбранный пакет можно разобрать по слоям и посмотреть его байты.
- Сбои и переключения стоят в том же списке, их можно показать отдельно клавишей `E`.

Нажмите `F` и напишите, что искать:

| Фильтр | Что покажет |
|---|---|
| `dns` | какие адреса сайтов узнаёт компьютер |
| `example.com` | всё, где встречается это имя |
| `ip.addr == 1.1.1.1` | всё, что связано с этим адресом |
| `dns \|\| icmp` | вопросы к DNS и ping вместе |

Содержимое зашифрованных страниц и переписки монитор не показывает: видно только, с каким адресом идёт связь. Чтобы видеть все пакеты в Windows, нужен [Npcap](https://npcap.com). Для переключения сетей он не нужен.

### Безопасность и ваши данные

- **Ничего не отправляет.** Нет регистрации, рекламы и сбора статистики. Программа обращается только к адресам, которыми проверяет интернет. Их список виден в настройках, его можно заменить своим.
- **Пароли от Wi-Fi не видит.** Их хранит система, Switcher только просит подключиться к сети с таким-то именем.
- **Пакеты не записывает.** Они лежат в памяти, пока открыт монитор, и на диск не попадают.
- **Права администратора** нужны, потому что без них Windows и Linux не дают менять маршруты и видеть пакеты.
- **Сети без пароля** сами не используются: такую же может создать кто угодно. Их можно отметить вручную.
- **Код открыт:** всё, что делает программа, можно прочитать здесь.

### Вопросы и ответы

**Она складывает скорость двух сетей?**
Нет. В каждый момент работает одна сеть, остальные ждут.

**Нужно держать окно открытым?**
Нет. Закройте все окна, программа продолжит работать в значке у часов.

**Сколько трафика уходит на проверки?**
Около 80 МБ в сутки на основной сети и 8 МБ на каждой запасной. Если трафик платный, поставьте проверку запасных раз в 60 секунд или реже.

**Что будет, если интернет пропал везде?**
Значок станет красным. Программа продолжит проверять и перейдёт на первую сеть, которая заработает.

**Можно выбрать сеть самому?**
Да. Правая кнопка на значке у часов, там же можно вернуть автоматический выбор.

**Почему звонок или игра прерываются при переключении?**
У другой сети другой адрес в интернете, и открытое соединение не может на неё переехать. Сайты просто загрузятся снова, а звонок придётся набрать ещё раз.

**У меня есть VPN. Они подружатся?**
Пока работает основная сеть, Switcher VPN не трогает. На запасной сети трафик пойдёт напрямую, мимо VPN. Если это для вас важно, учтите это заранее.

**Нужно ли включать геолокацию?**
Нет. Если «Расположение» в Windows выключено, система не говорит, какие роутеры рядом. Switcher всё равно перейдёт на другой, но искать будет дольше.

**Как обновить и как удалить?**
Обновить: откройте новый `switcher-setup.exe`, настройки сохранятся. Удалить: «Параметры» → «Приложения» → Switcher.

### Что важно знать

- Переключается только IPv4.
- Кабель, USB-модем и телефон в режиме модема должны быть подключены заранее: включить их за вас программа не может.
- Роутеры различаются по имени сети Wi-Fi. Если у двух роутеров оно одинаковое, выбирает между ними сама система.
- В Linux и на роутере значка и окна настроек нет: там есть монитор и файл настроек. Переход между роутерами в Linux требует NetworkManager.
- Переход между роутерами, работа на OpenWrt и с USB-модемом проверены на имитации, на настоящих устройствах пока нет.

Что-то пошло не так? Напишите в [Issues](../../issues), что вы делали и что увидели. Если прикладываете журнал, помните, что в нём есть адреса ваших сетей.

### Подробнее

- [Полная инструкция](docs/manual.md): все настройки, клавиши и фильтры
- [Установка в Linux](docs/linux.md)
- [Что нового в каждой версии](../../releases)

### Собрать самому

Программа написана на [Go](https://go.dev/dl/), нужна версия 1.25 или новее. Библиотеки уже лежат в папке `third_party`.

```sh
go run ./tools/build   # всё появится в папке dist
go test .              # проверить код
```

---

## English

**A program that moves your computer to a backup internet connection when the main one fails.**

Windows · Linux · OpenWrt · free, no ads, no account

[What for](#what-it-is-for) · [How it works](#how-it-works) · [Download](#download) · [Start](#start-it-on-windows) · [Settings](#what-you-can-set) · [Monitor](#the-monitor) · [Safety](#safety-and-your-data) · [Questions](#questions-and-answers)

### What it is

Your provider has an outage and the cable internet is gone. Normally you notice it yourself, switch to Wi-Fi or your phone, and later remember to switch back.

Switcher does this for you. It keeps checking whether each of your networks has internet. When the main one fails, the computer is on a backup within seconds. When the main one recovers, Switcher returns to it.

**It notices a cable and USB by itself.** Plug in Ethernet, a USB modem or a phone used as a modem, and Switcher starts watching this network at once, with nothing to set up.

**Several routers? It moves between them too.** When the router your Wi-Fi uses is switched off or loses the internet, Switcher connects the computer to the second one, and if that does not help, to the third. It uses the passwords that Windows already remembers.

![The Routers tab: which ones to use and in what order](docs/images/routers-en.png)

### What it is for

| Situation | What Switcher does |
|---|---|
| You work or study from home | an outage does not leave you offline |
| There are two or three routers at home or in the office | when one fails, the computer connects to the next one by itself |
| The power goes out and the router with it | a laptop on battery moves to a phone or to a router that still works |
| A computer runs unattended | it gets back online even when nobody is around |
| The cable is plugged in, but sites do not open | Switcher checks the internet itself, not just the cable, and leaves such a network |
| The internet works, but very slowly | it can move to another network when latency or loss is high |
| The connection keeps dropping and the provider does not believe you | the log shows when it was lost and when it came back |

You need at least **two networks**, such as a cable and Wi-Fi from another provider, a phone as a modem, or two Wi-Fi routers. Connect to each router once in the usual way, so that the system remembers its password.

### How it works

```
1. Ethernet   active (no internet)
2. Wi-Fi      active (ping 23 ms)     ◄── traffic goes here
3. Phone      active (ping 48 ms)         waits for its turn
```

1. There is a list of networks in order: the top one is the main network, the rest are backups. A cable goes before Wi-Fi, and USB goes last because mobile traffic may cost money. You can change the order.
2. Switcher checks the main network every second and the spare ones less often, to save their traffic.
3. After three failures in a row it leads traffic to the next working network. If a cable is unplugged, at once.
4. When the main network has answered ten times in a row, traffic returns to it. This keeps the program from jumping back and forth when the internet comes and goes.
5. When a Wi-Fi router fails and there is no better network, it connects to the next router. This takes several seconds.
6. It tries to return to the previous router after 10 minutes, and only while the internet is almost unused, so that a film or a call is not cut off.

**How it knows that there is internet.** It does not trust the word "Connected". It opens a short connection to reliable addresses: `1.1.1.1`, `8.8.8.8` and `9.9.9.9`. If at least one answers, there is internet. If all three are silent, there is none, even with the cable plugged in and full Wi-Fi signal.

**What changes in the system.** The settings of your networks stay as they are. The program adds two temporary routes, which tell the system what network to use, and removes them when they are no longer needed.

![The monitor: Ethernet is down, Wi-Fi is in use](docs/images/monitor-en.png)

### An example

At home there is a cable from one provider, Wi-Fi from another, and a phone with mobile internet.

| What happened | What Switcher did |
|---|---|
| Everything works | the computer uses the cable, the icon near the clock is green |
| The first provider has an outage, the cable is still in | within seconds the internet goes through Wi-Fi, the icon is orange, a message appears near the clock |
| The Wi-Fi router hangs too | connects to the second router if there is one, or moves to the phone plugged in by USB |
| The first provider has fixed everything | returns to the cable, the icon is green again |

All of this stays in the log. It looks like this (the addresses of networks are left out here):

```
2026-12-23 20:14:09  FAIL    Ethernet  No internet connection
2026-12-23 20:14:09  SWITCH  Wi-Fi     SWITCHED TO BACKUP NETWORK: Wi-Fi (no internet)
2026-12-23 21:02:31  OK      Ethernet  Internet is reachable
2026-12-23 21:02:31  SWITCH  Ethernet  Now on the primary network: Ethernet
```

### Download

| System | File |
|---|---|
| Windows 10 and 11 (64-bit), installer | [switcher-setup.exe](../../releases/latest/download/switcher-setup.exe) |
| Windows 10 and 11 (64-bit), no installation | [switcher-windows.zip](../../releases/latest/download/switcher-windows.zip) |
| Linux x86-64 | [switcher-linux-amd64.tar](../../releases/latest/download/switcher-linux-amd64.tar), instructions inside |
| OpenWrt router | [the `switcher-openwrt-…` files](../../releases/latest) and the [manual](docs/manual.md#english) |

Nothing else is needed: the whole program is one file.

### Start it on Windows

1. Open `switcher-setup.exe` and press Install. Or unpack `switcher-windows.zip` and open `switcher.exe`.
2. Answer Yes when Windows asks about administrator rights: routes cannot be changed without them.
3. The settings window opens, and Switcher is already watching the connected networks. If the order suits you, just close the window. If not, order them with the ▲ ▼ arrows and press Save.

From then on Switcher works by itself in the icon near the clock:

| Icon | Meaning |
|---|---|
| 🟢 green | the main network is in use |
| 🟠 orange | a backup network is in use, or the connection is poor |
| 🔴 red | no internet anywhere, or no networks are chosen |
| 🔵 blue | the first check is running |

A click on the icon opens the monitor, a right click opens the menu: settings, choosing a network by hand, autostart, exit.

![The settings window](docs/images/settings-en.png)

**Want to see it work?** Connect two networks and pull out the internet cable. A message appears within seconds, and sites keep opening.

**It does not open?**
- A blue SmartScreen window: choose "More info" → "Run anyway". The program has no paid digital signature.
- Nothing appears at all: right-click the file → Properties → Unblock → OK, and open it again. If that does not help, take `switcher-windows.zip`.

### What you can set

You do not have to set anything, but you can change almost everything. Every setting is explained in plain words in the window.

| Tab | What is there |
|---|---|
| **Networks** | which networks to use and in what order; the ping, address and speed of each |
| **Routers** | which Wi-Fi routers to move to, which one to try second, which third, and which to leave alone |
| **Checks** | which addresses to check, how often, and how long to wait. TCP, ping, DNS, HTTP and HTTPS |
| **Switching** | when to leave a slow network, whether to return to the main one, your own commands on failure and on return |
| **Program** | start with Windows, messages near the clock, the log, the language: Russian or English |

### The monitor

A window in the spirit of Wireshark that shows what is going on in your networks.

- At the top are all networks: state, ping, loss, speed and addresses. The Ethernet and USB ports are always there. Nothing plugged in: `inactive`. Plugged in: `active` with the ping.
- Below is the list of packets: who, where to, which protocol. The program understands ARP, IPv4, IPv6, ICMP, TCP, UDP, DNS, DHCP, HTTP, TLS, QUIC and others.
- You can take a packet apart by layer and look at its bytes.
- Failures and switches are in the same list; the `E` key shows only them.

Press `F` and type what to look for:

| Filter | What it shows |
|---|---|
| `dns` | which site addresses the computer looks up |
| `example.com` | everything that contains this name |
| `ip.addr == 1.1.1.1` | everything to and from this address |
| `dns \|\| icmp` | DNS questions and pings together |

The monitor does not show what is inside encrypted pages and messages, only which address the connection goes to. To see every packet on Windows you need [Npcap](https://npcap.com). Switching works without it.

### Safety and your data

- **It sends nothing.** No account, no ads, no statistics. The program only contacts the addresses it uses to check the internet. The list is in the settings, and you can replace it with your own.
- **It does not see Wi-Fi passwords.** The system keeps them; Switcher only asks it to connect to a network by name.
- **It does not record packets.** They stay in memory while the monitor is open and never reach the disk.
- **Administrator rights** are needed because without them Windows and Linux do not let a program change routes and see packets.
- **Networks without a password** are not used by themselves: anyone can set up one with the same name. You can tick them by hand.
- **The code is open:** you can read here everything the program does.

### Questions and answers

**Does it add up the speed of two networks?**
No. One network is in use at a time, the others wait.

**Do I have to keep the window open?**
No. Close all windows, and the program keeps working in the icon near the clock.

**How much traffic do the checks take?**
About 80 MB a day on the main network and 8 MB on each spare one. If traffic is paid, check the spare ones every 60 seconds or less often.

**What if there is no internet anywhere?**
The icon turns red. The program keeps checking and moves to the first network that works.

**Can I choose the network myself?**
Yes. Right-click the icon near the clock; the automatic choice is there too.

**Why does a call or a game break when it switches?**
Another network has another address on the internet, and an open connection cannot move to it. Sites simply load again, but a call has to be started once more.

**I use a VPN. Will they get along?**
While the main network works, Switcher leaves the VPN alone. On a backup network traffic goes directly, past the VPN. If this matters to you, take it into account beforehand.

**Do I need to turn Location on?**
No. If Location is off in Windows, the system does not say which routers are in range. Switcher still moves to another one, but the search takes longer.

**How do I update or remove it?**
To update, open a new `switcher-setup.exe`; the settings stay. To remove, use Settings → Apps → Switcher.

### Good to know

- IPv4 only.
- A cable, a USB modem or a phone used as a modem must already be connected: the program cannot turn them on for you.
- Routers are told apart by the name of the Wi-Fi network. If two routers share one name, the system itself chooses between them.
- On Linux and on a router there is no icon and no settings window: there is the monitor and a settings file. Moving between routers on Linux needs NetworkManager.
- Moving between routers, OpenWrt and USB modems have been tested in a simulation, not on real devices yet.

Something went wrong? Write in [Issues](../../issues) what you did and what you saw. If you attach the log, remember that it contains the addresses of your networks.

### More

- [Manual](docs/manual.md#english): settings, keys and filters
- [Installing on Linux](docs/linux.md)
- [What is new in every version](../../releases)

### Build it yourself

The program is written in [Go](https://go.dev/dl/), version 1.25 or newer. The libraries are already in `third_party`.

```sh
go run ./tools/build   # everything appears in the dist folder
go test .              # test the code
```

---

Switcher uses the Go standard library, `golang.org/x/sys` and `golang.org/x/term`: see [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).

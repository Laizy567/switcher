# Switcher 2.3.0

[Русский](#русский) · [English](#english)

## Русский

Следит за сетями по вашему списку. Если в основной пропал интернет или связь стала плохой, переводит трафик на следующую, а когда основная восстановилась, возвращает обратно.

**Ethernet и USB подхватываются сами.** Подключили кабель, USB-модем или телефон в режиме модема: Switcher сразу начинает следить за этой сетью. Кабель встаёт в списке перед Wi-Fi, а USB в конец, потому что мобильный трафик может быть платным. Чтобы программа не трогала такую сеть, снимите с неё галочку. Чтобы ничего не подхватывать, снимите галочку «Сразу подхватывать Ethernet и USB» на вкладке «Переключение».

Что написано рядом с сетью:

| Состояние | Что значит |
|---|---|
| `inactive` | ничего не подключено |
| `active (пинг 10 мс)` | подключено, интернет есть |
| `active (пинг 400 мс, плохо)` | интернет есть, но хуже, чем вы разрешили в настройках |
| `active (нет интернета)` | подключено, но интернета нет |
| `active (нет адреса)` | кабель вставлен, но сеть ещё не выдала адрес |
| `active (не проверяется)` | подключено, но галочки нет |

Строка «USB» видна, пока в портах USB нет ни модема, ни телефона. Подключите его, и вместо неё появится сеть со своим именем. Запасные сети проверяются раз в 10 секунд, поэтому их пинг меняется реже.

**Важно:** кабель, USB-модем и телефон в режиме модема должны быть подключены заранее. К другому роутеру по Wi-Fi программа подключается сама.

### Несколько роутеров
Одна карта Wi-Fi работает только с одним роутером. Если он выключился или остался без интернета, Switcher подключает компьютер ко второму, а если не поможет, к третьему и дальше по списку. Это занимает несколько секунд.

**Подготовить:** один раз подключитесь к каждому роутеру обычным способом с галочкой «Подключаться автоматически». Пароли остаются в системе, программа их не видит и не хранит.

**Выбрать порядок:** настройки → вкладка «Роутеры». Отметьте нужные, расставьте стрелками и нажмите «Сохранить». Если список не трогать, программа берёт все запомненные сети с паролем, сначала с самым сильным сигналом.

**Проверить:** выньте кабель интернета из роутера, к которому подключён компьютер. Через несколько секунд появится сообщение «ПЕРЕКЛЮЧЕНО НА ДРУГОЙ РОУТЕР», а значок станет оранжевым.

* Пока работает сеть, которая стоит в списке выше Wi-Fi, программа роутеры не трогает.
* Если вы сами выбрали другой роутер, программа с этим не спорит.
* Через 10 минут она попробует вернуться на прежний роутер, но только когда интернетом почти не пользуются. Время меняется на вкладке «Переключение», 0 отключает возврат.
* Чтобы отключить Wi-Fi, выключите его кнопкой в Windows. Если просто нажать «Отключиться», программа подключит его снова.
* Сети без пароля сами не берутся: такую же может создать кто угодно. Их можно отметить вручную.
* Если у двух роутеров одинаковое имя сети, программа их не различает: выбирает сама система.
* Если написано «неизвестно», Windows не даёт узнать, какие сети рядом. Включите «Параметры» → «Конфиденциальность и защита» → «Расположение», и поиск станет быстрее.

### Windows
Нужна 64-битная Windows 10 или 11.
1. Откройте `switcher-setup.exe`, разрешите права администратора и нажмите «Установить». Если Windows покажет синее окно «Система Windows защитила ваш компьютер», нажмите «Подробнее» и «Выполнить в любом случае»: у программы нет платной цифровой подписи.
2. При первом запуске программа сразу берётся за подключённые сети и открывает настройки. Если список и порядок вас устраивают, просто закройте окно. Если нет, поправьте галочки, расставьте сети стрелками и нажмите «Сохранить». Верхняя сеть основная.
3. Программа живёт в значке у часов. Окна можно закрывать, она продолжит работать. Если значка не видно, он под стрелкой `^`.

| Значок | Что значит |
|---|---|
| зелёный | работает основная сеть |
| оранжевый | работает запасная сеть, или связь плохая |
| красный | интернета нет ни в одной сети, или сети не выбраны |
| синий | идёт первая проверка |

Щелчок по значку открывает монитор, правая кнопка открывает меню: настройки, выбор сети вручную, автозапуск, выход.

**Автозапуск** включается и отключается галочкой «Запускать вместе с Windows» в меню значка или в настройках на вкладке «Программа». Запуск происходит после входа в Windows.

**Обновить:** откройте новый `switcher-setup.exe`, настройки сохранятся. **Удалить:** «Параметры» → «Приложения» → Switcher.

**Не открывается, и ошибки нет:** нажмите на файл правой кнопкой → «Свойства» → «Разблокировать» → «ОК» и откройте снова. Если не помогло, запустите программу без установки.

**Без установки:** распакуйте `switcher-windows.zip` и откройте `switcher.exe`, он работает из любой папки. Настройки и журнал лежат рядом с ним. Для автозапуска такую папку сначала перенесите в `C:\Program Files`: при автозапуске программа получает права администратора без вопроса, и в обычной папке её файлы могла бы подменить вредная программа.

**Захват пакетов** требует Npcap, он ставится вместе с Wireshark. Без него программа берёт пакеты у самой Windows: только IPv4, а входящие может скрывать брандмауэр. На переключение сетей это не влияет.

### Linux
Значка и окна настроек здесь нет, настройки хранятся в файле.
1. `tar -xf switcher-linux-amd64.tar`, затем в новой папке `sudo ./switcher`. Первый запуск создаст `switcher.json` с подключёнными сетями и откроет монитор.
2. Чтобы изменить список или порядок, поправьте `networks` в этом файле. Сети с `"off": true` не используются.
3. Запустите ещё раз. Как поставить программу насовсем, написано в `README.md` внутри архива.

### Роутер (OpenWrt)
Это не прошивка: программа ставится на роутер, где уже стоит OpenWrt. Заводские прошивки так не умеют.
1. `uname -m` и модель роутера подскажут файл: `mipsle` (MediaTek), `mips` (Atheros/QCA), `arm64`, `armv7`.
2. `scp -O switcher-openwrt-XXX root@192.168.1.1:/usr/bin/switcher`
3. `scp -O switcher.openwrt root@192.168.1.1:/etc/init.d/switcher`
4. `scp -O switcher.json root@192.168.1.1:/etc/` и в нём `"log_file": "/tmp/switcher.log"`, чтобы не изнашивать флеш.
5. `chmod +x /usr/bin/switcher /etc/init.d/switcher; /etc/init.d/switcher enable; /etc/init.d/switcher start`

Запасной интерфейс должен быть в зоне `wan` файрвола, иначе у устройств за роутером интернета через него не будет. Свободного места нужно около 4,5 МБ на MIPS и 6 МБ на ARM. На MIPS нет проверок `https://`.

### Монитор
Устроен как Wireshark: сверху сети, ниже список пакетов, разбор выбранного пакета по слоям и его байты. События самой программы стоят в том же списке с протоколом `SWITCHER`.

| Клавиша | Что делает |
|---|---|
| `Q` / `S` / `L` | закрыть / настройки (Windows) / язык |
| `B` / `A` | следующая сеть вручную / автоматически |
| `F` или `/` | фильтр, `Esc` убирает его |
| `E` | только события switcher |
| `Пробел` | пауза захвата |
| `Tab`, `Esc` | перейти к разбору и байтам, вернуться к списку |
| `Enter`, `→`, `←` | открыть или закрыть слой |
| стрелки, PgUp/PgDn, Home | листать |
| `End` | следить за новыми пакетами |

Фильтры: `tcp`, `!arp`, `dns || icmp`, `ip.addr == 1.1.1.1`, `ip.src == 192.168.1.0/24`, `tcp.port == 443 && !tls` или просто слово, например `example.com`. На роутере через SSH поставьте `!tcp.port == 22`, иначе будете видеть собственное подключение. Пакеты хранятся только в памяти и в журнал не пишутся.

### Настройки
В Windows у каждой есть описание в окне. В файле они называются так:

| Имя | Что задаёт |
|---|---|
| `networks` | сети по порядку: `interface`, `gateway` (пусто: определяется сам), `off` |
| `targets` | адреса для проверки: `1.1.1.1:443`, `ping://1.1.1.1`, `dns://8.8.8.8/ya.ru`, `http://…`, `https://…` |
| `interval_sec`, `idle_interval_sec` | как часто проверять основную и запасные сети |
| `timeout_ms`, `fail_count`, `restore_count` | сколько ждать ответа, неудач до переключения, удач до возврата |
| `dns_servers`, `dns_cache_sec`, `tls_min` | чем узнавать адреса сайтов, сколько их помнить, наименьшая версия TLS |
| `max_latency_ms`, `max_jitter_ms`, `max_loss_percent` | при какой связи уходить на другую сеть, 0 выключает |
| `quality_window` | за сколько последних проверок считать качество |
| `auto_wired` | подхватывать ли Ethernet и USB, `true` или `false` |
| `auto_return`, `hold_sec` | возвращаться ли самому, как часто можно переключаться |
| `router_switch`, `router_return_min` | искать ли другой роутер, через сколько минут пробовать вернуться (0: никогда) |
| `on_failover`, `on_restore` | свои команды при сбое и при возврате |
| `log_level`, `log_format`, `log_file`, `log_max_kb` | журнал: `error`/`info`/`debug`, `text`/`json`, файл, размер |
| `open_monitor`, `notify`, `capture`, `language` | окно при запуске, сообщения, захват, `ru`/`en` |

Старый файл с `primary` и `backup` читается, при сохранении он обновится.

### Как это работает
Программа открывает соединения с адресами из `targets` через каждую сеть. Три неудачи подряд (отключён кабель: сразу) означают сбой: добавляются маршруты `0.0.0.0/1` и `128.0.0.0/1` через следующую рабочую сеть. Ваши маршруты не меняются. После 10 удачных проверок основной сети они удаляются. Если система сама предпочитает другую сеть из списка, такие же маршруты ведут на вашу верхнюю.

Трафик проверок: около 80 МБ в сутки на основной сети и 8 МБ на каждой запасной. Если он платный, увеличьте интервалы.

### Ограничения
* Только IPv4. IPv6-трафик не переключается.
* Открытые соединения (звонок, игра, загрузка) при переключении оборвутся.
* VPN: пока работает основная сеть, программа его не трогает. На запасной сети трафик пойдёт напрямую, мимо VPN.
* DNS провайдера основной сети может не отвечать через запасную: пропишите 1.1.1.1 или 8.8.8.8.

## English

Watches the networks in your list. When the main one loses the internet or gets poor, traffic moves to the next one, and returns once the main one recovers.

**Ethernet and USB join by themselves.** Plug in a cable, a USB modem or a phone used as a modem, and Switcher starts watching this network at once. A cable goes before Wi-Fi in the list, and USB goes last because mobile traffic may cost money. Remove the tick of such a network to keep it out, or turn off "Use Ethernet and USB at once" on the Switching tab (`auto_wired` in the file).

Next to every network you see `inactive` when nothing is plugged in, or `active` with the ping: `active (ping 10 ms)`. In place of the ping there may be a problem: `no internet`, or `no address` when the cable is in but the network has not given an address yet. `not checked` means that the network has no tick. The "USB" line is there while no modem or phone is plugged in; after that its network takes this place. Backups are checked every 10 seconds, so their ping changes less often.

**Important:** a cable, a USB modem or a phone used as a modem must already be connected. The program connects to another Wi-Fi router by itself.

**Several routers:** one Wi-Fi card uses one router at a time. When that router is switched off or loses the internet, Switcher connects to the second one, then to the third and so on; this takes several seconds. Connect to each router once in the usual way with "Connect automatically" ticked: the passwords stay in the system. Choose and order the routers on the Routers tab; without a list the program takes every remembered network that has a password, the strongest first. To test it, pull the internet cable out of the router in use. While a network above Wi-Fi in the list works, the routers are left alone, and your own choice of a router is respected. After 10 minutes the program tries to return to the previous router, but only while the internet is almost unused (`router_return_min`, 0 turns it off). To turn Wi-Fi off, use the Wi-Fi button in Windows: after a plain "Disconnect" the program connects again. Networks without a password are not used unless you tick them. Two routers with the same network name are not told apart. If the state is "unknown", turn on Location in Windows privacy settings to make the search faster. In the file: `router_switch`, `router_return_min` and `routers` (`name`, `off`).

**Windows** (10 or 11, 64-bit): open `switcher-setup.exe`, allow administrator rights and press Install. If a blue SmartScreen window appears, choose "More info" and "Run anyway": the program has no paid digital signature. At the first start the program takes the connected networks at once and opens the settings. If the list and the order suit you, just close the window; if not, change the ticks and the order and press Save. The program lives in the icon near the clock (green: main network, orange: a backup one or a poor connection, red: no internet, blue: first check). Click it for the monitor, right-click for the menu. Autostart is a tick in that menu and in the settings. To update, run a new `switcher-setup.exe`, the settings stay; to remove, use the Apps page of Windows Settings. If the file does not open and shows no error, right-click it → Properties → Unblock → OK, and open it again. To run the program without installing it, unpack `switcher-windows.zip` and open `switcher.exe`: it works from any folder and keeps its settings there; for autostart keep that folder in `C:\Program Files`, because at startup the program gets administrator rights without a question. Packet capture needs Npcap (it comes with Wireshark).

**Linux:** there is no icon and no settings window. Unpack `switcher-linux-amd64.tar`; `sudo ./switcher` creates `switcher.json` with the connected networks and opens the monitor; to change the list or the order, edit `networks` in that file and start again. `README.md` in the archive tells how to install it as a service.

**OpenWrt:** `switcher.openwrt` goes to `/etc/init.d/switcher`, the program to `/usr/bin/switcher`, settings to `/etc/switcher.json`, the log to `/tmp`; add the backup interface to the `wan` firewall zone. It is a program for OpenWrt, not a firmware image. It needs about 4.5 MB on MIPS (without `https://` checks) and 6 MB on ARM.

**Monitor keys:** `Q` close, `S` settings, `L` language, `B` next network by hand, `A` auto, `F` filter, `E` events only, `Space` pause, `Tab` next pane, `Enter` open or close a layer, `End` follow. Filters: `tcp`, `!arp`, `ip.addr == 1.1.1.1`, `tcp.port == 443 && !tls`, or any word. Packets stay in memory and are never written to the log.

**Checks:** `1.1.1.1:443`, `ping://1.1.1.1`, `dns://8.8.8.8/example.com`, `http://…`, `https://…`. They take about 80 MB a day on the main network and 8 MB on each spare one; increase the intervals if traffic is paid.

**Limits:** IPv4 only; open connections drop on switching; on a backup network traffic goes past a VPN.

# Слабые серверы: сжатие памяти и swap

Статус: заметка для будущего гайда «Molo на слабом железе», 2026-12-04. Сделано: swap для контейнера Android в holtdroid (решения #240 и #241), swap для устройств Molo на хостах с zram и проверка `swap` в `molo doctor`. Не сделаны гайд для хоста и замеры. Связано: [install.md](install.md), эконом-режим устройств (`internal/devices/economy.go`).

## Идея

На VPS с 2–4 ГБ памяти добавить сжатие памяти (zram) и несколько ГБ swap на диске, чтобы Android и сервер Molo помещались с запасом. Android на телефонах и так живёт на zram, и анонимная память его процессов хорошо сжимается.

## Что мешало [V]

До holtdroid `35aeb990` `provider/docker` создавал контейнеры Android и агента с `MemorySwap` равным `Memory` (`androidHostConfig` и конфиг агента в `provider/docker/docker.go`). Так Docker запрещал контейнеру swap, и Android при лимите упирался в OOM контейнера. Контейнер агента swap не использует и сейчас.

## Что нужно сделать

1. **holtdroid, `provider/docker` (готово):** `resources.limits.swap` провайдера и `resources.swap` устройства (`MemorySwap = Memory + swap`, `0` — без swap), swap и zram хоста в `HostInfo`, расход swap устройства в метриках агента, предупреждение, если Docker не умеет ограничивать swap.
2. **Molo (готово, кроме оценки сервера):** на хосте с zram `molo provider` ставит swap устройств равным `resources.limits.memory` (3Gi), если `provider.docker.resources.limits.swap` не задан, а эконом-устройства получают свой swap 1536Mi, как и память; на дисковом swap не включает. `doctor` показывает swap и zram и предлагает zram на слабом сервере. Эконом-режим (`devices.Constrained`) swap пока не учитывает.
3. **Гайд для хоста** (Ubuntu/Debian):
   - zram: `zram-tools` или `systemd-zram-generator`, `zstd`, размер около 50–100% RAM, приоритет выше дискового swap;
   - swap-файл на 2–4 ГБ как запасной слой (`fallocate`, `mkswap`, `/etc/fstab`), `vm.swappiness` повыше для zram (100–180 на ядрах 5.8+);
   - как проверить: `zramctl`, `swapon --show`, `free -m`.
4. **Замеры** на тарифах 2 vCPU / 2 GB и 2 / 4 GB (как в сравнении VPS от 2026-12-04): сколько приложений держится открытыми без перезапусков, холодные запуски, CPU на сжатие, поведение при OOM. Сравнить «лимит 1.5 ГиБ без swap» с «лимит 1.5 ГиБ + zram».

## Ожидания [U]

- zram с `zstd` сжимает память Android примерно в 2–3 раза ценой нескольких процентов CPU; на двух ядрах это заметно, на четырёх почти нет.
- Дисковый swap на VPS медленный и подходит только как страховка от OOM, не для активной памяти.
- Lowmemorykiller внутри Android видит лимит cgroup; со swap он начнёт убивать фоновые приложения позже, что и нужно.

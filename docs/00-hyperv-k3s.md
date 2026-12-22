# Этап 0. Виртуалка на Hyper-V и k3s

Итог этапа: Ubuntu-виртуалка с постоянным IP, на ней Docker (для сборки образов)
и k3s — облегчённый Kubernetes в одном бинарнике, со встроенными Traefik и хранилищем для дисков.

> Windows Server 2016 перестаёт получать обновления безопасности после января 2027 года.
> Для хоста, недоступного из интернета, это терпимо; Linux-виртуалку при желании
> потом можно перенести на новый хост, просто скопировав `.vhdx`.

## 1. Подготовка на Windows Server (PowerShell от администратора)

Скачайте ISO **Ubuntu Server 24.04 LTS** (последнюю точечную версию) с ubuntu.com, например в `D:\ISO\`, и подставьте имя файла ниже.

```powershell
# Внешний коммутатор: виртуалка получит адрес в вашей домашней сети, как обычный компьютер.
# Имя адаптера посмотрите командой Get-NetAdapter. Если внешний коммутатор уже есть — пропустите.
New-VMSwitch -Name "External" -NetAdapterName "Ethernet" -AllowManagementOS $true

# Виртуалка 2-го поколения: 4 ядра, 8 ГБ, диск 60 ГБ.
New-VM -Name "k3s-1" -Generation 2 -MemoryStartupBytes 8GB `
       -NewVHDPath "D:\VMs\k3s-1.vhdx" -NewVHDSizeBytes 60GB -SwitchName "External"
Set-VMProcessor -VMName "k3s-1" -Count 4

# Динамическая память мешает Kubernetes правильно планировать поды — отключаем.
Set-VMMemory -VMName "k3s-1" -DynamicMemoryEnabled $false

# Для Linux нужен этот шаблон Secure Boot, иначе установщик не загрузится.
Set-VMFirmware -VMName "k3s-1" -SecureBootTemplate MicrosoftUEFICertificateAuthority

Add-VMDvdDrive -VMName "k3s-1" -Path "D:\ISO\ubuntu-24.04.x-live-server-amd64.iso"
Set-VMFirmware -VMName "k3s-1" -FirstBootDevice (Get-VMDvdDrive -VMName "k3s-1")

# Автозапуск вместе с хостом.
Set-VM -Name "k3s-1" -AutomaticStartAction Start -AutomaticStopAction ShutDown

Start-VM -Name "k3s-1"
vmconnect localhost "k3s-1"
```

## 2. Установка Ubuntu

В установщике:

- язык English (так проще гуглить ошибки), раскладка по вкусу;
- сеть — DHCP пока оставить; **запомните MAC-адрес и IP**;
- диск — использовать весь, LVM можно оставить;
- имя пользователя, например `admin`;
- **отметьте «Install OpenSSH server»**;
- дополнительные snap-пакеты не нужны.

После перезагрузки извлеките ISO: `Set-VMDvdDrive -VMName k3s-1 -Path $null`.

### Постоянный IP

Проще всего — **резервирование DHCP в роутере** по MAC-адресу виртуалки
(MAC: `Get-VMNetworkAdapter -VMName k3s-1`). Дальше в инструкциях адрес — `192.168.1.50`;
подставьте свой.

### Подключение по SSH

В Windows Server 2016 нет встроенного `ssh`. Варианты: подключаться с другого компьютера
(в Windows 10/11 `ssh` есть), поставить PuTTY или WinSCP (WinSCP заодно копирует файлы).

```
ssh admin@192.168.1.50
```

## 3. Подготовка системы (на виртуалке)

```bash
sudo apt update && sudo apt -y upgrade
sudo apt -y install docker.io docker-buildx make git jq curl
sudo usermod -aG docker $USER      # Docker без sudo (перелогиньтесь после этой команды)

sudo timedatectl set-timezone Europe/Moscow
sudo hostnamectl set-hostname k3s-1
```

Kubernetes не любит swap; k3s с ним работает, но лучше выключить:

```bash
sudo swapoff -a
sudo sed -i '/ swap / s/^/#/' /etc/fstab
```

## 4. Установка k3s

```bash
curl -sfL https://get.k3s.io | sh -s - --write-kubeconfig-mode 644

# kubectl без sudo
mkdir -p ~/.kube && cp /etc/rancher/k3s/k3s.yaml ~/.kube/config
echo 'export KUBECONFIG=~/.kube/config' >> ~/.bashrc
echo 'alias k=kubectl' >> ~/.bashrc && source ~/.bashrc
```

Проверка:

```bash
kubectl get nodes            # STATUS = Ready
kubectl get pods -A          # системные поды: coredns, traefik, local-path-provisioner, metrics-server
```

Что вы только что получили:

| Компонент | Зачем |
|---|---|
| **containerd** | запускает контейнеры (Docker на виртуалке нужен только для сборки образов) |
| **CoreDNS** | DNS внутри кластера: сервис `catalog` доступен по имени `catalog` |
| **Traefik** | Ingress-контроллер: принимает HTTP на портах 80/443 виртуалки |
| **local-path-provisioner** | создаёт постоянные диски для подов (папки на виртуалке) |
| **metrics-server** | `kubectl top pods` — сколько CPU и памяти едят поды |

## 5. Первый под «hello»

Чтобы почувствовать основные объекты до нашего проекта:

```bash
kubectl create deployment hello --image=nginxdemos/hello --replicas=2
kubectl expose deployment hello --port=80
kubectl create ingress hello --rule="/*=hello:80"
kubectl get pods -o wide
```

Откройте на телефоне `http://192.168.1.50/` и несколько раз обновите страницу:
имя сервера будет меняться — Service раскидывает запросы между двумя подами.

Попробуйте:

```bash
kubectl delete pod -l app=hello --wait=false   # удалить поды — Deployment сразу создаст новые
kubectl scale deployment hello --replicas=4
kubectl logs -l app=hello --tail=5
```

Убрать за собой: `kubectl delete deployment,service,ingress hello`.

Дальше — [01-deploy.md](01-deploy.md).

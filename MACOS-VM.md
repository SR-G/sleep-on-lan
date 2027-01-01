# Testing on macOS, in a virtual machine

How to run `sol` on macOS from a Linux computer, with QEMU and [OSX-KVM](https://github.com/kholia/OSX-KVM). See [INSTALL.md](INSTALL.md#under-macos) for the installation on a real Mac.

## macOS versions

| Version | Number | Release | Last update | `sol` (go 1.26) |
| --- | --- | --- | --- | --- |
| Sierra | 10.12 | September 2016 | 10.12.6 | No |
| Monterey | 12 | October 2021 | 12.7.6 | Yes |
| Ventura | 13 | October 2022 | 13.7.8 | Yes |
| Sonoma | 14 | September 2023 | 14.8.10 | Yes |
| Sequoia | 15 | September 2024 | | Yes |
| Tahoe | 26 | September 2025 | | Yes |
| Golden Gate | 27 | | | Yes, but not in this VM : Apple Silicon only |

## Create the VM

```bash
cd ~
git clone --depth 1 --recursive https://github.com/kholia/OSX-KVM.git
cd OSX-KVM
./fetch-macOS-v2.py                             # choose the version
dmg2img -i BaseSystem.dmg BaseSystem.img
qemu-img create -f qcow2 mac_hdd_ng.img 256G    # maximum size, grows when needed
```

In `OpenCore-Boot.sh` :

- Sequoia and Tahoe : use the `-cpu Skylake-Client` line instead of the `Penryn` one.
- To reach the VM from the host, replace `-netdev user,id=net0,hostfwd=tcp::2222-:22` with `-netdev bridge,id=net0,br=virbr0` (`/etc/qemu/bridge.conf` must contain `allow virbr0`).

## Start

```bash
echo 1 | sudo tee /sys/module/kvm/parameters/ignore_msrs    # after each boot of the host
virsh -c qemu:///system net-start default                   # creates virbr0
./OpenCore-Boot.sh
virsh -c qemu:///system net-dhcp-leases default             # IP of the VM
```

## Test `sol`

Use the `sol-darwin-amd64` archive. In the VM :

```bash
xattr -d com.apple.quarantine sol    # if "sol cannot be opened because the developer cannot be verified"
./sol
```

From the host (`27:18:c9:00:54:52` is the reversed MAC address of the VM, displayed in the logs at start) :

```bash
curl http://<IP>:8009/
wakeonlan -i 192.168.122.255 27:18:c9:00:54:52
```

## Results

| Feature | In the VM (Intel) |
| --- | --- |
| Start, UDP ports 7 and 9 without `root` | OK |
| Trigger through HTTP and UDP | OK |
| `pmset sleepnow` | Accepted (exit code 0), but **the VM does not sleep** |

The virtual screen prevents the VM from sleeping, not `sol` : `pmset -g assertions` displays `System sleep preventers: .Display_boot`. Sleep can only be tested on a real Mac ([#78](https://github.com/SR-G/sleep-on-lan/issues/78)).

#!/usr/bin/env bash
# Runs the USB drive test of the agent in a throwaway virtual machine with an emulated USB stick (used by control-check).
#   scripts/usb-vm.sh agent.test     (made with: CGO_ENABLED=0 go test -c -o agent.test ./internal/agent)
set -euo pipefail
bin=$(readlink -f "$1"); work=$(mktemp -d); trap 'rm -rf "$work"' EXIT; cd "$work"
command -v qemu-system-x86_64 >/dev/null && command -v cloud-localds >/dev/null || { sudo apt-get update -q; sudo apt-get install -yq --no-install-recommends qemu-system-x86 qemu-utils cloud-image-utils; }
curl -fsSLo base.img https://cloud-images.ubuntu.com/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img
qemu-img create -q -f qcow2 -b base.img -F qcow2 disk.img 6G
truncate -s 64M stick.img; mkfs.ext4 -q -L HELMSTICK stick.img
truncate -s 200M tool.img; mkdir tool; cp "$bin" tool/agent.test; mkfs.ext4 -q -F -L HELMTOOL -d tool tool.img
cat > user-data <<'CFG'
#cloud-config
runcmd:
  - [sh, -c, "mkdir -p /mnt/tool /media/stick; mount -L HELMTOOL /mnt/tool; mount -L HELMSTICK /media/stick; echo x > /media/stick/there.txt; lsblk -o NAME,TRAN,LABEL,MOUNTPOINTS > /dev/ttyS0; HELM_REAL_CONTROL=1 HELM_USB_MOUNT=/media/stick /mnt/tool/agent.test -test.run ControlDriveForReal -test.v > /root/out 2>&1; r=$?; cat /root/out > /dev/ttyS0; echo HELM-EXIT-$r > /dev/ttyS0; sync; sleep 5; poweroff -f"]
CFG
cloud-localds seed.img user-data
accel=tcg; [ -e /dev/kvm ] && { sudo chmod 666 /dev/kvm; accel=kvm; }
timeout 600 qemu-system-x86_64 -accel $accel -m 1500 -smp 2 -nographic -no-reboot \
  -drive file=disk.img,if=virtio -drive file=seed.img,if=virtio,format=raw -drive file=tool.img,if=virtio,format=raw \
  -device qemu-xhci -drive file=stick.img,if=none,id=stick,format=raw -device usb-storage,drive=stick,serial=HELM0001,removable=on > console.log 2>&1 || true
grep -aE 'control_|usb control|on its own|HELM-EXIT|PASS|FAIL|NAME|sd[a-z]|vd[a-z]' console.log | tail -80 || { echo "The virtual machine did not get as far as the test:"; tail -c 6000 console.log; }
grep -aq 'HELM-EXIT-0' console.log && grep -aq -- '--- PASS: TestControlDriveForReal' console.log

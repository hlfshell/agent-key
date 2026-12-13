#!/usr/bin/env bash
# Guided flashing for an Adafruit NeoKey Trinkey M0 on Linux.
set -euo pipefail
umask 077

scripts=(boot.py key_lights.py code.py)
runtime_name=adafruit-circuitpython-adafruit_neokey_trinkey_m0-en_US-10.3.2.uf2
runtime_sha=0617adf1168c9c57ca14ef9cd7ea9d18d9c2df3643ac62bc3ef5f4c0cf8bcaa9
runtime_url="https://downloads.circuitpython.org/bin/adafruit_neokey_trinkey_m0/en_US/$runtime_name"
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)

die() { printf '%s\n' "$*" >&2; exit 1; }

ask() {
    local answer
    read -r -p "$1 [y/N] " answer
    [[ $answer =~ ^([Yy]|[Yy][Ee][Ss])$ ]]
}

find_neokey() {
    local entry seen='' vendor product
    for entry in /sys/bus/usb/devices/*; do
        [[ -r $entry/idVendor && -r $entry/idProduct ]] || continue
        read -r vendor < "$entry/idVendor" || continue
        read -r product < "$entry/idProduct" || continue
        [[ $vendor == 239a && $product =~ ^(00ff|80ff|8100)$ ]] || continue
        [[ -z $seen ]] || die 'More than one NeoKey is connected. Unplug the others and run this script again.'
        seen=$(readlink -f -- "$entry") || continue
    done
    if [[ -n $seen ]]; then printf '%s\n' "$seen"; fi
}

wait_neokey() {
    local want=$1 found deadline=$((SECONDS + 35))
    while (( SECONDS < deadline )); do
        found=$(find_neokey) || exit 1
        if [[ $want == absent && -z $found ]]; then return; fi
        if [[ $want == present && -n $found ]]; then printf '%s\n' "$found"; return; fi
        sleep 0.35
    done
    if [[ $want == present ]]; then
        die 'No NeoKey detected. Check the port or try a USB data adapter.'
    fi
    die 'The NeoKey is still connected. Unplug it before continuing.'
}

# Bind labels to the detected USB port before opening a filesystem.
volume_for() {
    local label=$1 pid=$2 link="/dev/disk/by-label/$1" found block path
    found=$(find_neokey) || return 2
    [[ $found == "$usb" && -r $usb/idProduct && -e $link ]] || return 1
    [[ $(< "$usb/idProduct") == "$pid" ]] || return 1
    block=$(readlink -f -- "$link") || return 1
    [[ -b $block ]] || return 1
    path=$(readlink -f -- "/sys/class/block/${block##*/}") || return 1
    if [[ $path != "$usb/"* ]]; then
        printf '%s belongs to a different USB device.\n' "$label" >&2
        return 2
    fi
    printf '%s\n' "$block"
}

wait_volume() {
    local label=$1 pid=$2 block status deadline=$((SECONDS + 45))
    while (( SECONDS < deadline )); do
        if block=$(volume_for "$label" "$pid"); then
            printf '%s\n' "$block"
            return
        else
            status=$?
            if (( status != 1 )); then exit "$status"; fi
        fi
        sleep 0.35
    done
    die "$label did not appear. Check the NeoKey connection and try again."
}

mountpoint_for() {
    local result
    result=$(findmnt -nrf --source "$1" -o TARGET) || return 1
    [[ -n $result ]] || return 1
    printf '%b\n' "$result"
}

mount_volume() {
    local block=$1 path attempt
    if ! path=$(mountpoint_for "$block"); then
        printf 'Mounting %s…\n' "$block" >&2
        # The kernel can publish a volume before UDisks has registered it.
        for attempt in {1..5}; do
            timeout 5s udisksctl mount --no-user-interaction -b "$block" >&2 || true
            if path=$(mountpoint_for "$block"); then break; fi
            sleep .5
        done
        [[ -n $path ]] || die 'Mount failed. Open the board in your file manager or see the Linux notes in RESTORE.md.'
    fi
    printf '%s\n' "$path"
}

check_runtime() {
    grep -Eq '^Board ID:[[:blank:]]*adafruit_neokey_trinkey_m0[[:space:]]*$' boot_out.txt ||
        die 'This CIRCUITPY drive does not identify itself as the expected NeoKey.'
    if [[ ${1:-} == pinned ]]; then
        grep -Eq '^Adafruit CircuitPython 10\.3\.2([[:space:];]|$)' boot_out.txt ||
            die 'The NeoKey did not report CircuitPython 10.3.2.'
    fi
}

check_scripts() {
    local name
    for name in "${scripts[@]}"; do
        cmp -s -- "$firmware/$name" "$name" || die "Verification failed for $name."
    done
}

if [[ ${1:-} == --help || ${1:-} == -h ]]; then
    printf 'Usage: %s [firmware-directory]\n' "${0##*/}"
    exit
fi
[[ $# -le 1 ]] || die "Usage: ${0##*/} [firmware-directory]"
for command in cmp findmnt grep readlink sha256sum sync timeout udisksctl; do
    command -v "$command" >/dev/null || die "Required Linux command missing: $command"
done

usb=$(find_neokey)
if [[ -z $usb ]]; then
    read -r -p 'Plug in one Adafruit NeoKey Trinkey M0, then press Enter. '
    usb=$(wait_neokey present)
fi
printf 'Detected NeoKey on USB port %s (239a:%s).\n' "${usb##*/}" "$(< "$usb/idProduct")"
if ! ask 'Flash CircuitPython and install the agent-key scripts?'; then
    printf 'Flash skipped.\n'
    exit
fi

firmware=${1:-$script_dir}
if [[ $# -eq 0 && -d $script_dir/restore ]]; then
    firmware=$script_dir/restore
elif [[ $# -eq 0 && ! -f $script_dir/boot.py && -d $script_dir/../firmware ]]; then
    firmware=$script_dir/../firmware
fi
firmware=$(cd -- "$firmware" && pwd)
for name in "${scripts[@]}"; do
    [[ -f $firmware/$name ]] || die "Missing $name in $firmware."
done
image=$firmware/$runtime_name
if [[ ! -f $image ]]; then image=$firmware/runtime/$runtime_name; fi
if [[ ! -f $image ]]; then
    command -v curl >/dev/null || die 'The UF2 is missing. Install curl or extract the firmware restore ZIP.'
    download=$(mktemp -d)
    trap 'rm -f -- "$download/$runtime_name"; rmdir -- "$download"' EXIT
    image=$download/$runtime_name
    printf 'Downloading the pinned CircuitPython runtime…\n'
    curl -fsSL --max-time 45 -o "$image" "$runtime_url"
fi
printf '%s  %s\n' "$runtime_sha" "$image" | sha256sum --check --status ||
    die 'The UF2 checksum does not match the pinned runtime.'

backup_root=${XDG_DATA_HOME:-"$HOME/.local/share"}/agent-key/firmware-backups
mkdir -p -- "$backup_root"
backup=$(mktemp -d "$backup_root/flash.XXXXXXXX")
if current=$(volume_for CIRCUITPY 8100); then
    current_mount=$(mount_volume "$current")
    (
        cd -- "$current_mount"
        check_runtime
        for name in "${scripts[@]}" main.py; do
            if [[ -f $name ]]; then cp -- "$name" "$backup/"; fi
        done
    )
    udisksctl unmount -b "$current"
elif [[ $? != 1 ]]; then
    exit 1
fi

if [[ $(< "$usb/idProduct") != 00ff ]]; then
    printf '%s\n' 'Quickly press the tiny RESET button twice.' \
        'The NeoPixel should turn green and a drive named TRINKEYBOOT should appear.'
fi
boot=$(wait_volume TRINKEYBOOT 00ff)
boot_mount=$(mount_volume "$boot")
(
    cd -- "$boot_mount"
    grep -Eq '^Board-ID:[[:blank:]]*SAMD21E18A-NeoKeyTrinkey-v0[[:space:]]*$' INFO_UF2.TXT ||
        die 'The bootloader drive does not match the Adafruit NeoKey Trinkey M0.'
    if [[ -f CURRENT.UF2 ]]; then cp -- CURRENT.UF2 "$backup/"; fi
    printf 'Backup directory: %s\n' "$backup"
    printf '%s\n' 'Copying the verified UF2. Leave the key plugged in while it restarts.'
    if ! cp -- "$image" . || ! sync -f .; then
        printf '%s\n' 'The copy or sync was interrupted. Checking whether the NeoKey restarted into CircuitPython.' >&2
    fi
)

runtime=$(wait_volume CIRCUITPY 8100)
runtime_mount=$(mount_volume "$runtime")
(
    cd -- "$runtime_mount"
    check_runtime pinned
    for name in "${scripts[@]}"; do cp -- "$firmware/$name" .; done
    sync -f .
    check_scripts
)
printf '%s\n' 'CircuitPython 10.3.2 detected. All three agent-key scripts match.'
verify=false
if ask 'Verify the files and test the USB handshake after reconnecting?'; then verify=true; fi
printf '%s\n' 'Close any files or terminals on CIRCUITPY so it can unmount.'
udisksctl unmount -b "$runtime"
read -r -p 'Unplug the NeoKey, then press Enter. '
wait_neokey absent
printf '%s\n' 'Plug the NeoKey back into the same port without pressing reset. This loads boot.py.'
[[ $(wait_neokey present) == "$usb" ]] || die 'The NeoKey reconnected to a different port. Reconnect it to the original port and inspect CIRCUITPY.'

if $verify; then
    runtime=$(wait_volume CIRCUITPY 8100)
    runtime_mount=$(mount_volume "$runtime")
    (
        cd -- "$runtime_mount"
        check_runtime pinned
        check_scripts
    )
    udisksctl unmount -b "$runtime"
    printf '%s\n' 'CircuitPython 10.3.2 and all three agent-key scripts verified after reconnect.'
    state_dir=${XDG_RUNTIME_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}}
    if [[ -S $state_dir/agent-key/events.sock ]]; then
        printf '%s\n' 'The helper may own the port. Skipped direct serial test. Run agentkey doctor and check for Connected.'
    elif command -v python3 >/dev/null && [[ -f $script_dir/test_neokey.py ]]; then
        timeout 15s python3 "$script_dir/test_neokey.py" ||
            die 'Serial test failed. Check port permissions, close any serial monitor and retry test_neokey.py.'
        printf '%s\n' 'PASS: NeoKey answered the handshake and acknowledged named and RGB commands.'
    else
        printf '%s\n' 'Skipped serial test (requires Python 3 and test_neokey.py). Start agent-key and check agentkey doctor.'
    fi
fi

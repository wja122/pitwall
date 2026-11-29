#!/bin/sh
# Shown for interactive SSH and console shells after the static PAM MOTD.
[ -t 1 ] || return 0

state() {
    result=$(systemctl is-active "$1" 2>/dev/null || true)
    case "$result" in
        active|activating|deactivating|inactive|failed) printf '%s' "$result" ;;
        *) printf 'unknown' ;;
    esac
}

green='\033[1;32m'
yellow='\033[1;33m'
red='\033[1;31m'
reset='\033[0m'

colour() {
    case "$1" in
        active) printf '%b%s%b' "$green" "$1" "$reset" ;;
        activating|deactivating) printf '%b%s%b' "$yellow" "$1" "$reset" ;;
        *) printf '%b%s%b' "$red" "$1" "$reset" ;;
    esac
}

splash=$(state pitwall-splash.service)
setup=$(state pitwall-setup.service)
dashboard=$(state pitwall.service)
ip=$(hostname -I 2>/dev/null | awk '{print $1}')
[ -n "$ip" ] || ip='waiting for network'

printf '\n  PITWALL STATUS\n'
printf '  matrix splash  %s\n' "$(colour "$splash")"
printf '  setup portal   %s\n' "$(colour "$setup")"
printf '  dashboard      %s\n' "$(colour "$dashboard")"
printf '  primary IP     %s\n' "$ip"

if [ "$setup" = active ]; then
    printf '  phase          SETUP MODE — scan the matrix QR or join PITWALL-SETUP\n'
elif [ "$dashboard" = active ]; then
    printf '  phase          RACE READY\n'
else
    printf '  phase          BOOTING / CHECK: systemctl --no-pager status pitwall-setup pitwall\n'
fi
printf '\n'

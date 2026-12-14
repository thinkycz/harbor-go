if [ -x /usr/bin/python3 ]; then exec /usr/bin/python3 -IB -; fi
# Do not interpret the Python payload as shell input.
export LC_ALL=C
disk=$(df -Pk / | awk 'END{gsub(/%/,"",$5);print $5+0}')
ram=$(awk '/^MemTotal:/{total=$2}/^MemAvailable:/{free=$2}END{if(total>0&&free>0)print int(100-100*free/total)}' /proc/meminfo)
load=$(awk '{printf "%.2f %.2f %.2f",$1,$2,$3}' /proc/loadavg)
printf '{"basic":{},"health":{"items":[{"name":"Linux","ram":"%s","disk":"%s","load":"%s"}]},"runtimes":{"items":[{"name":"python3","state":"Missing"}' "$ram" "$disk" "$load"
for tool in git nginx certbot php node supervisorctl crontab systemctl; do
 state=Missing
 if command -v "$tool" >/dev/null 2>&1; then state=Installed; fi
 printf ',{"name":"%s","state":"%s"}' "$tool" "$state"
done
printf ']}}\n'

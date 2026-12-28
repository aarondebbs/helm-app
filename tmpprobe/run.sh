set -x
sw_vers
DB="/Library/Application Support/com.apple.TCC/TCC.db"
A="/Library/Application Support/Helm/HelmMenu.app"
rows() { sudo sqlite3 "$DB" "select service,client,client_type,auth_value,auth_reason,hex(csreq) from access where client like '%elm%'" > /tmp/rows
  while IFS='|' read s c t a r h; do echo "ROW $s|$c|type=$t|auth=$a|reason=$r|$(echo "$h" | xxd -r -p > /tmp/r.bin; csreq -r /tmp/r.bin -t)"; done < /tmp/rows; }
chk() { sudo rm -f /tmp/res; T=$(date '+%Y-%m-%d %H:%M:%S'); touch /tmp/go; for i in $(seq 40); do [ -s /tmp/res ] && break; sleep .5; done; echo "== $1"; cat /tmp/res
  sleep 2; sudo log show --start "$T" --info --debug --predicate 'subsystem == "com.apple.TCC"' 2>/dev/null | grep -E 'AUTHREQ_SUBJECT|BUNDLE_ATTRIBUTION|AUTHREQ_RESULT|AUTHREQ_PROMPTING|PROMPT|does not match|Failed to match' | grep -iv cloudd | cut -c60-420 | sort -u | head -${2:-14}; rows; }
grant() { # what the switch in System Settings writes: the client with the requirement of the code as it is now
  codesign -dr- "$2" 2>/dev/null | sed 's/^# //;s/^designated => //' > /tmp/req; cat /tmp/req; csreq -r /tmp/req -b /tmp/req.bin; X=$(xxd -p /tmp/req.bin | tr -d '\n')
  for s in kTCCServiceAccessibility kTCCServiceScreenCapture; do sudo sqlite3 "$DB" "insert or replace into access (service,client,client_type,auth_value,auth_reason,auth_version,csreq,indirect_object_identifier) values ('$s','$1',$3,2,4,1,X'$X','UNUSED')"; done; sudo killall tccd; sleep 2; }
clean() { sudo sqlite3 "$DB" "delete from access where client like '%elm%'"; sudo killall tccd; sleep 1; }
openssl rand -hex 32 > "$RUNNER_TEMP/t.key"
sudo mkdir -p "/Library/Application Support/Helm"; echo '{}' | sudo tee "/Library/Application Support/Helm/agent.conf"
build() { go build -ldflags "-X main.v=$1" -o bin/a$1 ./tmpprobe; sed -i '' "s/^let captures/let build$1 = \"$1\"; let captures/" installer/macos/HelmIO.swift; installer/build-pkg.sh 0.0.$1 bin/a$1 $(go env GOARCH) bin/$1.pkg >/dev/null 2>&1; }
inst() { sudo installer -pkg bin/$1.pkg -target / >/dev/null; sleep 3; codesign -dr- "$A" 2>&1 | grep desig; }
mkdir -p bin; eval "$(installer/mac-identity.sh "$RUNNER_TEMP/t.key")"
build 3; build 4
clean; sudo installer -pkg bin/3.pkg -target / >/dev/null; sleep 6; echo "== after the first start"; rows
screencapture -x /tmp/s1.png; sleep 1
"$A/Contents/MacOS/HelmMenu" --ask-access; sleep 3; echo "== after asking again"; rows; pgrep -l HelmMenu
sudo sqlite3 "$DB" "update access set auth_value=2 where client like '%helm%'"; sudo killall tccd; sleep 2
chk "switched on in the entries macOS made"
inst 4; chk "signed 4 over 3"
sips -Z 1200 /tmp/s1.png --out "$RUNNER_TEMP/shot.png" >/dev/null

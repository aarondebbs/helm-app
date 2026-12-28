set -x
sw_vers; csrutil status; id; stat -f %Su /dev/console
DB="/Library/Application Support/com.apple.TCC/TCC.db"
A="/Library/Application Support/Helm/HelmMenu.app"
rows() { sudo sqlite3 "$DB" "select service,client,client_type,auth_value,auth_reason,length(csreq),hex(csreq) from access where client like '%elm%' or service in ('kTCCServiceAccessibility','kTCCServiceScreenCapture')" | tee /tmp/rows | cut -c1-90
  grep -i helm /tmp/rows | while IFS='|' read s c t a r l h; do [ -n "$h" ] && { echo "$h" | xxd -r -p > /tmp/r.bin; echo "$s $c auth=$a: $(csreq -r- -t < /tmp/r.bin)"; }; done; }
chk() { rm -f /tmp/res; T=$(date '+%Y-%m-%d %H:%M:%S'); touch /tmp/go; for i in $(seq 40); do [ -s /tmp/res ] && break; sleep .5; done; echo "== $1"; cat /tmp/res
  sleep 2; sudo log show --start "$T" --info --debug --predicate 'subsystem == "com.apple.TCC"' 2>/dev/null | grep -iE 'attribution|helm' | cut -c1-700 | head -${2:-12}; }
allow() { sudo sqlite3 "$DB" "update access set auth_value=2 where client like '%elm%'"; sudo killall tccd; sleep 2; }
# certificate
cd "$RUNNER_TEMP"
cat > c.cnf <<C
[req]
distinguished_name=d
x509_extensions=e
prompt=no
[d]
CN=Helm Cloud
[e]
basicConstraints=critical,CA:false
keyUsage=critical,digitalSignature
extendedKeyUsage=critical,codeSigning
C
/usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -keyout k.pem -out c.pem -days 3650 -config c.cnf
/usr/bin/openssl pkcs12 -export -inkey k.pem -in c.pem -out c.p12 -passout pass:x
security create-keychain -p x h.keychain; security unlock-keychain -p x h.keychain
security import c.p12 -k h.keychain -P x -T /usr/bin/codesign
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k x h.keychain >/dev/null
security list-keychains -d user -s h.keychain login.keychain
security find-identity h.keychain
SHA=$(security find-identity h.keychain | grep -oE '[0-9A-F]{40}' | head -1)
cd "$GITHUB_WORKSPACE"; mkdir -p bin
build() { # n, identity
  go build -ldflags "-X main.v=$1" -o bin/a$1 ./tmpprobe; echo "$1" >> installer/macos/HelmIO.swift.n
  sed -i '' "s/^let captures/let build$1 = \"$1\"; let captures/" installer/macos/HelmIO.swift
  installer/build-pkg.sh 0.0.$1 bin/a$1 arm64 bin/$1.pkg; }
sudo mkdir -p "/Library/Application Support/Helm"; echo '{}' | sudo tee "/Library/Application Support/Helm/agent.conf"
build 1; build 2
sudo installer -pkg bin/1.pkg -target /; sleep 3
codesign -d -r- -vv "$A" 2>&1; codesign -d -r- -vv "$A/Contents/MacOS/HelmIO" 2>&1; codesign --verify --strict -v "$A"
pgrep -lf Helm
chk "adhoc 1, nothing allowed" 40; rows
allow; chk "adhoc 1, allowed" 4
sudo installer -pkg bin/2.pkg -target /; sleep 3
chk "adhoc 2 over 1" 20; rows
echo "######## signed, same certificate"
sudo sqlite3 "$DB" "delete from access where client like '%elm%'"; sudo killall tccd
sgn() { sudo codesign --force --sign "$SHA" --keychain "$RUNNER_TEMP/h.keychain" --identifier com.helm.io "$A/Contents/MacOS/HelmIO"; sudo codesign --force --sign "$SHA" --keychain "$RUNNER_TEMP/h.keychain" "$A"; sudo codesign --force --sign "$SHA" --keychain "$RUNNER_TEMP/h.keychain" --identifier com.helm.agent /usr/local/bin/helm-agent; sudo launchctl kickstart -k system/com.helm.agent; sleep 2; codesign -dr- "$A" "$A/Contents/MacOS/HelmIO" /usr/local/bin/helm-agent 2>&1; }
sudo installer -pkg bin/1.pkg -target /; sgn
chk "signed 1, nothing allowed" 40; rows
allow; chk "signed 1 allowed" 4
sudo installer -pkg bin/2.pkg -target /; sgn
chk "signed 2 over 1" 20; rows

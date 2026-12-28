set -x
openssl rand -hex 32 > "$RUNNER_TEMP/test.key"
ID=$(installer/mac-identity.sh "$RUNNER_TEMP/test.key"); eval "$ID"
sudo --preserve-env=HELM_MAC_IDENTITY,HELM_MAC_KEYCHAIN env "PATH=$PATH" HELM_REAL_UPDATE=1 go test ./internal/updatecheck -run TestRealMacApp -v -count=1 -timeout 35m
# 2
# 3
# 4
# 5

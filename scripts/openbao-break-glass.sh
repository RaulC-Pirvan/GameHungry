# Emergency root token from the unseal keys, when no usable token exists (task 9.4).
# Uses the unauthenticated generate-root endpoints, which OpenBao keeps closed by default.
# Use with "source": it exports BAO_TOKEN in your shell and never prints the token.
#
# 1. In deploy/openbao/config.hcl, listener "tcp": add  disable_unauthed_generate_root_endpoints = false
# 2. make openbao && make unseal
# 3. source scripts/openbao-break-glass.sh        (asks for unseal keys at a hidden prompt)
# 4. Remove the line again, make openbao && make unseal. Revoke the root token when done.
# No "set -e" or "exit": in a sourced script they would close your terminal.

_bg_addr=${BAO_HOST_ADDR:-http://127.0.0.1:8200}/v1/sys/generate-root

# Start an attempt. 405 means the endpoints are still closed (step 1 not done).
_bg_start=$(curl -sS -w '\n%{http_code}' -X POST -d '{}' "$_bg_addr/attempt")
if [ "${_bg_start##*$'\n'}" != "200" ]; then
  echo "generate-root endpoints are closed (HTTP ${_bg_start##*$'\n'}): do step 1 and restart first" >&2
else
  _bg_json=${_bg_start%$'\n'*}
  _bg_nonce=$(printf '%s' "$_bg_json" | python3 -c 'import sys, json; print(json.load(sys.stdin)["nonce"])')
  _bg_otp=$(printf '%s' "$_bg_json" | python3 -c 'import sys, json; print(json.load(sys.stdin)["otp"])')
  _bg_encoded=""
  # One unseal key per prompt until the threshold is reached.
  while [ -z "$_bg_encoded" ]; do
    read -rsp "Unseal key: " _bg_key; echo
    _bg_resp=$(printf '%s\n%s' "$_bg_key" "$_bg_nonce" \
      | python3 -c 'import sys, json; k, n = sys.stdin.read().split("\n"); print(json.dumps({"key": k, "nonce": n}))' \
      | curl -sS -X POST --data @- "$_bg_addr/update")
    _bg_encoded=$(printf '%s' "$_bg_resp" | python3 -c 'import sys, json
d = json.load(sys.stdin)
if d.get("errors"): sys.stderr.write("error: " + "; ".join(d["errors"]) + "\n"); sys.exit(1)
if not d["complete"]:
    progress, required = d["progress"], d["required"]
    sys.stderr.write(f"progress {progress}/{required}\n")
print(d["encoded_token"] if d["complete"] else "")') || break
  done
  if [ -n "$_bg_encoded" ]; then
    # The encoded token is the root token XOR the one-time password, base64-encoded.
    export BAO_TOKEN=$(printf '%s\n%s' "$_bg_encoded" "$_bg_otp" | python3 -c 'import sys, base64
e, otp = sys.stdin.read().split("\n")
raw = base64.b64decode(e + "=" * (-len(e) % 4))
print(bytes(a ^ b for a, b in zip(raw, otp.encode())).decode())')
    echo "root token exported as BAO_TOKEN. Now close the endpoints again (step 4) and revoke it when done:"
    echo "  make bao c=\"token revoke -self\""
  fi
fi
unset _bg_addr _bg_start _bg_json _bg_nonce _bg_otp _bg_encoded _bg_key _bg_resp

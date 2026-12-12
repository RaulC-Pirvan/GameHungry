# Log in to OpenBao as a userpass user and export BAO_TOKEN in the CURRENT shell (task 9.4).
# Use with "source", not "./": only a sourced script can set variables in your shell.
#   source scripts/bao-login.sh            # user "admin"
#   source scripts/bao-login.sh someone    # another user
# The password is read at a hidden prompt and sent in the request body; the token is never printed.
# No "set -e" or "exit" here: in a sourced script they would close your terminal.

_bao_user=${1:-admin}
_bao_addr=${BAO_HOST_ADDR:-http://127.0.0.1:8200}   # OpenBao as seen from this machine

read -rsp "OpenBao password for $_bao_user: " _bao_pw; echo
# Password -> JSON on stdin -> curl -d @- : it never appears in a process argument list.
_bao_token=$(printf '%s' "$_bao_pw" \
  | python3 -c 'import sys, json; print(json.dumps({"password": sys.stdin.read()}))' \
  | curl -sS -X POST --data @- "$_bao_addr/v1/auth/userpass/login/$_bao_user" \
  | python3 -c 'import sys, json
d = json.load(sys.stdin)
if "auth" not in d or not d["auth"]:
    sys.stderr.write("login failed: " + "; ".join(d.get("errors", ["no token in response"])) + "\n"); sys.exit(1)
a = d["auth"]
policies, minutes = a["token_policies"], a["lease_duration"] // 60
sys.stderr.write(f"logged in as {sys.argv[1]}: policies {policies}, expires in {minutes} min\n")
print(a["client_token"])' "$_bao_user")

if [ -n "$_bao_token" ]; then
  export BAO_TOKEN=$_bao_token
fi
unset _bao_user _bao_addr _bao_pw _bao_token

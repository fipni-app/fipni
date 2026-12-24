#!/usr/bin/env bash
# Uses "fipni service" for real: as the administrator with a user of its own, and as
# one person with --just-me. What must work, and what must be refused. GitHub runs
# it at every push, on a computer that is thrown away afterwards.
#
# ONLY FOR A COMPUTER THAT IS THROWN AWAY AFTERWARDS. It makes and deletes the user
# "fipni", its folder /var/lib/fipni and the program /usr/local/bin/fipni, with
# everything in them. So it starts only when FIPNI_THROWAWAY=yes is set and none of
# the three is there.
#
# Usage: FIPNI_THROWAWAY=yes scripts/service-test.sh PROGRAM NEWER
#
# PROGRAM and NEWER are two builds of Fipni that give different versions. It needs
# Linux with systemd, curl, python3, and a user (not root) who may use sudo without
# a password.
set -uo pipefail

old=$(realpath "${1:-/nothing}") new=$(realpath "${2:-/nothing}")
if [ "${FIPNI_THROWAWAY:-}" != yes ] || [ ! -x "$old" ] || [ ! -x "$new" ] || [ "$(id -u)" = 0 ]; then
	sed -n '2,/^set /p' "$0" | sed '$d; s/^# \{0,1\}//' >&2
	exit 2
fi
program=/usr/local/bin/fipni home=/var/lib/fipni file=/etc/systemd/system/fipni.service
if id fipni >/dev/null 2>&1 || sudo test -e $home || [ -e $program ] || [ -e $file ]; then
	echo "Fipni, or a part of it, is on this computer already. Nothing was done." >&2
	exit 2
fi
export FIPNI_LANG=en
unset FIPNI_DATA
me=$(id -un) # not $USER, which a shell without a login may not have
fails=0
ok() { echo "   ok: $1"; }
bad() {
	echo "   FAILED: $1"
	[ -z "${2:-}" ] || sed 's/^/      /' <<<"$2" | head -30
	fails=$((fails + 1))
}
# has TITLE TEXT PART: PART must be in TEXT. is TITLE GOT WANT: they must be equal.
has() { if [[ $2 == *"$3"* ]]; then ok "$1"; else bad "$1 (no \"$3\")" "$2"; fi; }
is() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1: got \"$2\", want \"$3\""; fi; }
# run COMMAND...: what it printed in $out, and how it ended in $code.
run() {
	out=$("$@" 2>&1 </dev/null)
	code=$?
}
prop() { systemctl show fipni.service --property="$1" --value; }
person() { sudo -u fipni $program "$@"; }
asked() { curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:8765/api/v1/pages || true; }
nothing_made() {
	if id fipni >/dev/null 2>&1 || sudo test -e $home || [ -e $program ] || [ -e $file ]; then
		bad "$1: something was made" "$(ls -ld $home $program $file 2>&1)"
	else
		ok "$1: nothing was made"
	fi
}

echo "== refused, with nothing changed"
run "$old" service install
is "without sudo: fails" "$code" 1
has "without sudo: shows the command" "$out" "sudo $old service install"
nothing_made "without sudo"
run sudo "$old" service install --just-me
has "sudo with --just-me" "$out" "run it without sudo"
run sudo "$old" service install --data /tmp/x
has "sudo with --data" "$out" "--data goes only with --just-me"
run sudo "$old" approvals
has "any other command as the administrator" "$out" "Do not run fipni as the administrator"
run "$old" service status
is "status with nothing installed: fails" "$code" 1
has "status with nothing installed" "$out" "not installed"
for word in restart uninstall; do
	run sudo "$old" service $word
	is "$word with nothing installed: fails" "$code" 1
	has "$word with nothing installed" "$out" "not installed"
done
python3 -m http.server 8765 --bind 127.0.0.1 >/dev/null 2>&1 &
other=$!
sleep 1
run sudo "$old" service install
is "an address in use: fails" "$code" 1
has "an address in use: says so" "$out" "127.0.0.1:8765 cannot be used"
nothing_made "an address in use"
kill $other
wait $other 2>/dev/null
sudo useradd --create-home fipni
run sudo "$old" service install
has "an ordinary user called fipni" "$out" "there is a user called fipni already"
sudo userdel --remove fipni 2>/dev/null
sudo mkdir $home
run sudo "$old" service install
has "a folder of somebody else's" "$out" "does not belong to a user called fipni"
sudo rmdir $home
nothing_made "after these"

echo "== install under a user of its own"
run sudo "$old" service install
is "install" "$code" 0
[ "$code" = 0 ] || { echo "$out"; sudo journalctl -u fipni -n 40 --no-pager; exit 1; }
has "it says where it listens" "$out" "127.0.0.1:8765"
if [[ $out == *WARNING* ]]; then bad "a warning" "$out"; else ok "no warning"; fi
is "the program is the administrator's" "$(stat -c '%U:%G %a' $program)" "root:root 755"
is "the folder is closed" "$(sudo stat -c '%U:%G %a' $home)" "fipni:fipni 700"
is "the service file" "$(stat -c '%U:%G %a' $file)" "root:root 644"
is "it runs" "$(prop ActiveState)" active
is "it starts with the computer" "$(systemctl is-enabled fipni)" enabled
is "it runs as fipni" "$(ps -o user= -p "$(prop MainPID)")" fipni
is "the user cannot log in" "$(getent passwd fipni | cut -d: -f7)" /usr/sbin/nologin
is "it asks for a key" "$(asked)" 401
logs=$(sudo journalctl -u fipni --no-pager -o cat)
has "its messages can be read" "$logs" "Fipni is running at"
if [[ $logs == *"not protected"* ]]; then bad "approvals are not protected" "$logs"; else ok "approvals are protected"; fi

echo "== what the agents' user can and cannot do"
run ls $home
has "look into its folder" "$out" "Permission denied"
run $program approvals --data $home/.fipni
is "see the approvals" "$code" 1
run bash -c "echo x >>$program"
is "change the program" "$code" 1
run $program service status
is "status without sudo" "$code" 0
has "status: runs" "$out" "It is running, since 2"
has "status: starts by itself" "$out" "It starts with the computer."
for word in restart uninstall install; do
	run $program service $word
	is "$word without sudo: fails" "$code" 1
	has "$word without sudo: says how" "$out" "sudo $program service $word"
done
run "$old" service install --just-me
has "a second one with --just-me" "$out" "installed here already"
run sudo $program service status
has "status with sudo" "$out" "It is running"

echo "== the program is opened to others by mistake"
if [[ $out == *WARNING* ]]; then bad "a warning before that" "$out"; else ok "no warning before that"; fi
sudo chown "$me" $program
run $program service status
is "status: still runs" "$code" 0
has "status warns" "$out" "WARNING: approvals are not protected."
has "status names it" "$out" "on the way to it: $program"
run sudo $program service restart
is "restart" "$code" 0
has "restart warns" "$out" "WARNING: approvals are not protected."
sudo chown root $program
run sudo $program service restart
if [[ $out == *WARNING* ]]; then bad "a warning when it is closed again" "$out"; else ok "no warning when it is closed again"; fi
echo "== the person's commands, and an upgrade"
run person invite bot
is "invite" "$code" 0
pid=$(prop MainPID)
run sudo "$old" service install
has "the same program again" "$out" "Nothing was changed."
is "the same program again: not restarted" "$(prop MainPID)" "$pid"
run sudo "$new" service install
is "a newer program" "$code" 0
is "it is in place" "$($program version)" "$("$new" version)"
if [ "$(prop MainPID)" = "$pid" ]; then bad "still the old process"; else ok "started again"; fi
has "the data stayed" "$(person agents 2>&1)" bot
pid=$(prop MainPID)
sudo install -o root -g root -m 0755 "$old" $program
run sudo "$old" service install
if [ "$(prop MainPID)" = "$pid" ]; then bad "a program put there by hand: the one from before still runs"; else ok "a program put there by hand: started again"; fi
sudo chown "$me" $program
run sudo "$old" service install
is "a program that belongs to the person is replaced" "$(stat -c '%U:%G %a' $program)" "root:root 755"
sudo ln -sf "$new" $program
run sudo "$new" service install
if [ -L $program ]; then bad "a link to a file of the person's is left"; else ok "a link in the program's place is replaced"; fi

echo "== settings"
run person setup apply --backup-every 12h
is "setup as fipni" "$code" 0
run sudo $program service restart
is "restart" "$code" 0
pid=$(prop MainPID)
sudo cp $home/.fipni/config.json /tmp/fipni-config-kept
sudo sed -i 's/backup_every/backup_evry/' $home/.fipni/config.json
run sudo $program service restart
has "a mistake in the settings: refused" "$out" "backup_evry"
is "and Fipni goes on running" "$(prop MainPID)" "$pid"
echo "{\"backup_dir\": \"$home/.fipni/backups\"}" | sudo tee $home/.fipni/config.json >/dev/null
run sudo $program service restart
# "Would not start" is said before a stop; after one, Fipni's own messages name the mistake too.
has "backups inside the data folder: refused" "$out" "is inside the data folder; losing one would lose both. Fipni would not start with these settings"
# Fipni's own user can put anything there, and the administrator reads it.
sudo rm $home/.fipni/config.json
sudo -u fipni ln -s /etc/shadow $home/.fipni/config.json
run sudo $program service restart
has "a link in place of the settings: refused" "$out" "is not an ordinary file"
sudo -u fipni rm $home/.fipni/config.json
sudo -u fipni mkfifo $home/.fipni/config.json
run sudo timeout -k 2 10 $program service restart # in this order, or nothing could end it
has "a pipe in place of the settings: refused at once" "$out" "is not an ordinary file"
sudo -u fipni rm $home/.fipni/config.json
sudo mv $home/.fipni $home/.fipni-moved
sudo -u fipni ln -s /etc $home/.fipni
run sudo $program service restart
has "a link in place of the data folder: refused" "$out" "follows no link that leads out of $home"
sudo -u fipni rm $home/.fipni
sudo mv $home/.fipni-moved $home/.fipni
is "and Fipni goes on running after all these" "$(prop MainPID)" "$pid"
sudo install -o fipni -g fipni -m 0600 /tmp/fipni-config-kept $home/.fipni/config.json

for _ in 1 2 3 4 5 6; do run sudo $program service restart; done
is "the sixth restart in a row" "$code" 0

echo "== turned off for a while"
# As the tray sees it: another program, and a person without sudo.
run $program service status --json
has "status for another program, without sudo" "$out" '[{"own":true,"is":"running","since":"'
has "and where it takes connections, which only the system told" "$out" '"starts":"with_computer","listens":["127.0.0.1:8765"]}]'
run $program service stop
is "turned off without sudo: refused" "$code" 1
has "it shows the command" "$out" "sudo $program service stop"
run sudo $program service stop
is "turned off" "$code" 0
has "it says until when" "$out" "It starts with the computer."
has "it says how to turn it on" "$out" "sudo $program service restart"
is "nothing answers" "$(asked)" 000
run $program service status --json
has "status for another program: off" "$out" '[{"own":true,"is":"stopped","starts":"with_computer"}]'
run sudo $program service stop
is "turned off once more" "$code" 0
run sudo $program service restart
is "turned on again" "$code" 0
is "it answers" "$(asked)" 401

echo "== it comes back after a crash"
pid=$(prop MainPID)
if [ "$pid" = 0 ]; then bad "Fipni does not run, so nothing can crash"; else sudo kill -9 "$pid"; fi
sleep 2
run $program service status
is "status while it is away: fails" "$code" 1
has "status while it is away" "$out" "NOT running"
for _ in $(seq 40); do
	[ "$(asked)" = 401 ] && break
	sleep 0.5
done
is "back by itself" "$(asked)" 401

echo "== lines of the person's own in the service file"
sudo sed -i 's|^ReadWritePaths=.*|& -/media/usb/fipni-backups|' $file
run sudo "$old" service install
is "install keeps them" "$code" 0
has "and says so" "$out" "It was left as it is"
has "they are there" "$(cat $file)" "-/media/usb/fipni-backups"
run $program service status
has "the data folder is still known" "$out" "Its data folder: $home/.fipni"
sudo sed -i 's/backup_every/backup_evry/' $home/.fipni/config.json
run sudo $program service restart
has "a mistake in the settings is still refused" "$out" "Fipni would not start with these settings"
sudo sed -i 's/backup_evry/backup_every/' $home/.fipni/config.json

echo "== uninstall keeps the data"
run sudo $program service uninstall
is "uninstall" "$code" 0
has "says that the data is there" "$out" "$home, with the pages"
is "it is stopped" "$(prop ActiveState)" inactive
is "systemd does not know it any more" "$(prop LoadState)" not-found
is "nothing answers" "$(asked)" 000
if [ -e $file ]; then bad "the service file is there"; else ok "the service file is gone"; fi
has "the changed one is kept" "$(cat $file.old)" "-/media/usb/fipni-backups"
is "the program is there" "$(stat -c %U $program)" root
has "the data can still be read" "$(person agents 2>&1)" bot
run sudo $program service install
is "installed again" "$code" 0
has "with the data from before" "$(person agents 2>&1)" bot
sudo rm $file
run $program service status
has "its service file was deleted: status says that it does not start by itself" "$out" "To change that: sudo $program service install"
sudo systemctl daemon-reload
run $program service status
has "and still shows that it runs" "$out" "It is running"
run sudo $program service uninstall
is "and uninstall works" "$code" 0
is "it is stopped" "$(prop ActiveState)" inactive
is "nothing answers" "$(asked)" 000
sudo rm -r $home
sudo ln -s /nowhere $home
run sudo $program service install
has "a link in the place of its folder: refused" "$out" "or it is a link"
sudo rm $home
run sudo $program service install
is "with its folder deleted and its user there" "$code" 0
is "the folder is made again" "$(sudo stat -c '%U:%G %a' $home)" "fipni:fipni 700"
run sudo $program service uninstall
is "uninstalled again" "$code" 0
echo "   the commands it gives to delete the rest:"
grep -E '^  sudo (userdel|rm) ' <<<"$out" | sed 's/^ */      /'
while read -r line; do run bash -c "$line"; done < <(grep -E '^  sudo (userdel|rm) ' <<<"$out")
sudo rm -f $file.old /tmp/fipni-config-kept
nothing_made "after those"

echo "== as one person (--just-me)"
mine=$HOME/.local/bin/fipni unit=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/fipni.service
if [ -e "$mine" ] || [ -e "$unit" ] || [ -e "$HOME/.fipni" ]; then
	bad "a Fipni of this person's is there already: this part was left out"
else
	run env -u XDG_RUNTIME_DIR -u DBUS_SESSION_BUS_ADDRESS "$old" service install --just-me
	has "without a session" "$out" "logged in as yourself"
	# A session of one's own, which a computer that nobody sits at does not have.
	sudo loginctl enable-linger "$me"
	export XDG_RUNTIME_DIR=/run/user/$(id -u)
	for _ in $(seq 50); do
		systemctl --user show -p Version >/dev/null 2>&1 && break
		sleep 0.2
	done
	run "$old" service install --just-me --data ""
	has "an empty --data: refused" "$out" "--data needs the name of a folder"
	mkdir -m 500 "$HOME/.fipni" # Fipni starts, and cannot write there
	run "$old" service install --just-me
	is "a first start that fails" "$code" 1
	has "a first start that fails: says so" "$out" "and stopped again"
	chmod 700 "$HOME/.fipni"
	run "$old" service install --just-me
	is "install" "$code" 0
	has "the second try still shows the first steps" "$out" "Next, for the person"
	if [ -e "$unit.unfinished" ]; then bad "the mark of the first install is left"; else ok "nothing is left of the first try"; fi
	has "it warns" "$out" "WARNING: approvals are not protected."
	is "it asks for a key" "$(asked)" 401
	is "it runs as me" "$(ps -o user= -p "$(systemctl --user show fipni -p MainPID --value)" | cut -c1-7)" "$(cut -c1-7 <<<"$me")"
	is "its folder is closed" "$(stat -c %a "$HOME/.fipni")" 700
	run "$mine" service status
	is "status" "$code" 0
	has "status warns too" "$out" "WARNING: approvals are not protected."
	run "$new" service install
	is "a newer program, without the option" "$code" 0
	is "it is in place" "$("$mine" version)" "$("$new" version)"
	if [[ $out == *"Next, for the person"* ]]; then bad "an upgrade shows the first steps" "$out"; else ok "an upgrade does not show the first steps"; fi
	run env FIPNI_DATA=/tmp/another "$new" service install --just-me
	has "with another folder in FIPNI_DATA: only an upgrade" "$out" "Nothing was changed."
	run "$mine" service restart
	is "restart" "$code" 0
	run "$mine" service stop
	is "turned off" "$code" 0
	is "nothing answers" "$(asked)" 000
	run "$mine" service status --json
	has "status for another program" "$out" '[{"own":false,"is":"stopped","starts":"'
	run "$mine" service restart
	is "turned on again" "$code" 0
	run sudo "$old" service install
	has "one under its own user next to it" "$out" "cannot be used"
	run "$mine" service uninstall
	is "uninstall" "$code" 0
	is "nothing answers" "$(asked)" 000
	if [ -d "$HOME/.fipni/pages" ] && [ -x "$mine" ] && [ ! -e "$unit" ]; then ok "only the service file is gone"; else bad "not only the service file is gone" "$(ls -ld "$HOME/.fipni" "$mine" "$unit" 2>&1)"; fi
fi

if [ $fails -gt 0 ]; then
	echo "$fails checks FAILED."
	exit 1
fi
echo "All checks passed."

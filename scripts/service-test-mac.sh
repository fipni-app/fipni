#!/usr/bin/env bash
# Uses "fipni service" for real on a Mac: as the administrator with a user of its own,
# and as one person with --just-me. What must work, and what must be refused. The same
# as service-test.sh does on Linux. GitHub runs it at every push, on a Mac that is
# thrown away afterwards.
#
# ONLY FOR A MAC THAT IS THROWN AWAY AFTERWARDS. It makes and deletes the user and the
# group "fipni" and the folder /Library/Fipni, with everything in them. So it starts
# only when FIPNI_THROWAWAY=yes is set and none of them is there.
#
# Usage: FIPNI_THROWAWAY=yes scripts/service-test-mac.sh PROGRAM NEWER
#
# PROGRAM and NEWER are two builds of Fipni that give different versions. It needs
# curl, python3, and a person (not root) who is logged in at the Mac's screen and may
# use sudo without a password. It is written for the Mac's own bash, which is an old one.
set -uo pipefail

full() { (cd "$(dirname "$1")" 2>/dev/null && echo "$(pwd -P)/$(basename "$1")"); }
old=$(full "${1:-/nothing}") new=$(full "${2:-/nothing}")
if [ "${FIPNI_THROWAWAY:-}" != yes ] || [ "$(uname)" != Darwin ] || [ ! -x "$old" ] || [ ! -x "$new" ] || [ "$(id -u)" = 0 ]; then
	sed -n '2,/^set /p' "$0" | sed '$d; s/^# \{0,1\}//' >&2
	exit 2
fi
label=io.github.fipni-app.fipni
top=/Library/Fipni
program=$top/fipni home=$top/home log=$top/fipni.log file=/Library/LaunchDaemons/$label.plist
there() { id fipni >/dev/null 2>&1 || dscl . -read /Groups/fipni >/dev/null 2>&1 || [ -e $top ] || [ -e $file ]; }
if there; then
	echo "Fipni, or a part of it, is on this Mac already. Nothing was done." >&2
	exit 2
fi
export FIPNI_LANG=en
unset FIPNI_DATA
me=$(id -un)
fails=0
ok() { echo "   ok: $1"; }
bad() {
	echo "   FAILED: $1"
	[ -z "${2:-}" ] || echo "$2" | sed 's/^/      /' | head -30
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
# limited COMMAND...: the same as the administrator, for 20 seconds at most. A Mac has
# no "timeout".
limited() {
	run sudo perl -e 'my $p = fork; if (!$p) { exec @ARGV } $SIG{ALRM} = sub { kill 9, $p; print "still running after 20 seconds\n"; exit 124 }; alarm 20; waitpid $p, 0; exit $? >> 8' "$@"
}
# pid is the process of the service, asked of the system and not of launchd, whose
# answer Fipni itself reads. Only the administrator sees how others' were started.
pid() { sudo pgrep -f "^$program serve\$"; }
user_of() { ps -o user= -p "$1" | tr -d ' '; }
owner() { sudo stat -f '%Su:%Sg %Lp' "$1"; }
person() { sudo -H -u fipni $program "$@"; }
asked() { curl -s -m 5 -o /dev/null -w '%{http_code}' http://127.0.0.1:8765/api/v1/pages || true; }
# hung_up asks for something and waits until whoever answers hangs up. A Mac then goes
# on holding the address for the user of that program, for 30 seconds: another user is
# told that it is in use, also after the program has ended, and the administrator is not.
hung_up() {
	python3 -c 'import socket
s = socket.create_connection(("127.0.0.1", 8765), 5)
s.sendall(b"GET / HTTP/1.0\r\n\r\n")
while s.recv(4096): pass'
}
loaded() { launchctl print "$1/$label" >/dev/null 2>&1; }
nothing_made() {
	if there; then
		bad "$1: something was made" "$(ls -lde $top $home $file 2>&1; id fipni 2>&1)"
	else
		ok "$1: nothing was made"
	fi
}

echo "== this Mac"
sw_vers
uname -m
ls -lde / /Library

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
has "and the Mac's way to type it" "$out" "sudo -H -u fipni $program approvals"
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
for _ in $(seq 50); do
	[ "$(asked)" = 000 ] || break
	sleep 0.2
done
run sudo "$old" service install
is "an address in use: fails" "$code" 1
has "an address in use: says so" "$out" "127.0.0.1:8765 cannot be used"
nothing_made "an address in use"
hung_up # the install below comes right after it, as when a person stops their own Fipni first
kill $other
wait $other 2>/dev/null
sudo mkdir -m 777 $top
sudo chmod 777 $top
run sudo "$old" service install
has "a folder that everyone can change" "$out" "is not a folder that only the administrator can change"
sudo rmdir $top
nothing_made "after these"

echo "== install under a user of its own"
run sudo "$old" service install
is "install" "$code" 0
if [ "$code" != 0 ]; then
	echo "$out"
	sudo launchctl print system/$label
	sudo tail -n 40 $log
	echo "who has the address:"
	sudo lsof -nP -iTCP:8765
	netstat -an -p tcp | grep '[.]8765 '
	exit 1
fi
has "it says where it listens" "$out" "127.0.0.1:8765"
has "it says what to type next" "$out" "sudo -H -u fipni $program web password"
if [[ $out == *WARNING* ]]; then bad "a warning" "$out"; else ok "no warning"; fi
is "its folder is the administrator's" "$(owner $top)" "root:wheel 755"
is "the program is the administrator's" "$(owner $program)" "root:wheel 755"
is "the data's folder is closed" "$(owner $home)" "fipni:fipni 700"
is "the messages are closed" "$(owner $log)" "fipni:fipni 600"
is "the service file" "$(owner $file)" "root:wheel 644"
run plutil -lint $file
is "the Mac's own program finds no mistake in it" "$code" 0
is "it runs as fipni" "$(user_of "$(pid)")" fipni
is "the user has no shell" "$(dscl . -read /Users/fipni UserShell)" "UserShell: /usr/bin/false"
has "the user is hidden" "$(dscl . -read /Users/fipni IsHidden)" "IsHidden: 1"
uid=$(id -u fipni)
if [ "$uid" -ge 400 ] && [ "$uid" -lt 500 ]; then ok "the user's number is $uid"; else bad "the user's number is $uid"; fi
run dscl . -authonly fipni ""
if [ "$code" = 0 ]; then bad "the user can log in with an empty password"; else ok "an empty password does not fit"; fi
is "it asks for a key" "$(asked)" 401
logs=$(sudo cat $log)
has "its messages can be read" "$logs" "Fipni is running at"
has "it waited for the address of a program that had just stopped" "$logs" "127.0.0.1:8765 is in use. A Mac also says so"
if [[ $logs == *"not protected"* ]]; then bad "approvals are not protected" "$logs"; else ok "approvals are protected"; fi

echo "== what the agents' user can and cannot do"
run ls $home
has "look into its folder" "$out" "Permission denied"
run cat $log
has "read its messages" "$out" "Permission denied"
run $program approvals --data $home/.fipni
is "see the approvals" "$code" 1
run bash -c "echo x >>$program"
is "change the program" "$code" 1
run bash -c "mv $program $program.2"
is "move the program" "$code" 1
run sudo -u fipni touch $top/x
is "Fipni's own user cannot put a file next to the program" "$code" 1
run $program service status
is "status without sudo" "$code" 0
has "status: runs" "$out" "It is running, since 2"
has "status: starts by itself" "$out" "It starts with the computer."
has "status: where the messages are" "$out" "sudo tail -n 50 $log"
for word in restart uninstall install; do
	run $program service $word
	is "$word without sudo: fails" "$code" 1
	has "$word without sudo: says how" "$out" "sudo $program service $word"
done
run "$old" service install --just-me
has "a second one with --just-me" "$out" "installed here already"
run sudo $program service status
has "status with sudo" "$out" "It is running"

echo "== the person's commands, and an upgrade"
is "with -H, the home folder is Fipni's" "$(sudo -H -u fipni printenv HOME)" "$home"
run person invite bot
is "invite" "$code" 0
before=$(pid)
run sudo "$old" service install
has "the same program again" "$out" "Nothing was changed."
is "the same program again: not restarted" "$(pid)" "$before"
run sudo "$new" service install
is "a newer program" "$code" 0
is "it is in place" "$($program version)" "$("$new" version)"
if [ "$(pid)" = "$before" ]; then bad "still the old process"; else ok "started again"; fi
has "the data stayed" "$(person agents 2>&1)" bot
before=$(pid)
sudo cp "$old" $program.by-hand
sudo chown root:wheel $program.by-hand
sudo chmod 755 $program.by-hand
sudo mv $program.by-hand $program
run sudo "$old" service install
if [ "$(pid)" = "$before" ]; then bad "a program put there by hand: the one from before still runs"; else ok "a program put there by hand: started again"; fi
sudo chown "$me" $program
run sudo "$old" service install
is "a program that belongs to the person is replaced" "$(owner $program)" "root:wheel 755"
sudo ln -sf "$new" $program
run sudo "$new" service install
if [ -L $program ]; then bad "a link to a file of the person's is left"; else ok "a link in the program's place is replaced"; fi

echo "== settings"
run person setup apply --backup-every 12h
is "setup as fipni" "$code" 0
has "it says how to restart" "$out" "sudo $program service restart"
run sudo $program service restart
is "restart" "$code" 0
before=$(pid)
kept=$(mktemp)
sudo cat $home/.fipni/config.json >"$kept"
sudo sed -i '' 's/backup_every/backup_evry/' $home/.fipni/config.json
run sudo $program service restart
has "a mistake in the settings: refused" "$out" "backup_evry"
is "and Fipni goes on running" "$(pid)" "$before"
sudo rm $home/.fipni/config.json
# Fipni's own user can put anything there, and the administrator reads it.
sudo -u fipni ln -s /etc/master.passwd $home/.fipni/config.json
run sudo $program service restart
has "a link in place of the settings: refused" "$out" "is not an ordinary file"
sudo rm $home/.fipni/config.json
sudo -u fipni mkfifo $home/.fipni/config.json
limited $program service restart
has "a pipe in place of the settings: refused at once" "$out" "is not an ordinary file"
sudo rm $home/.fipni/config.json
sudo mv $home/.fipni $home/.fipni-moved
sudo -u fipni ln -s /etc $home/.fipni
run sudo $program service restart
has "a link in place of the data folder: refused" "$out" "follows no link that leads out of $home"
sudo rm $home/.fipni
sudo mv $home/.fipni-moved $home/.fipni
is "and Fipni goes on running after all these" "$(pid)" "$before"
sudo install -o fipni -g fipni -m 0600 "$kept" $home/.fipni/config.json
rm "$kept"
for _ in 1 2 3; do
	run sudo $program service restart
	is "a restart right after another" "$code" 0
done

echo "== turned off for a while"
run $program service status --json
has "status for another program, without sudo" "$out" '[{"own":true,"is":"running","since":"'
run sudo $program service stop
is "turned off" "$code" 0
is "nothing answers" "$(asked)" 000
run $program service status --json
has "status for another program: off" "$out" '[{"own":true,"is":"stopped","starts":"with_computer"}]'
run sudo $program service stop
is "turned off once more" "$code" 0
run sudo $program service restart
is "turned on again" "$code" 0
is "it answers" "$(asked)" 401

echo "== a service file that launchd would not start Fipni with"
before=$(pid)
kept=$(mktemp)
cat $file >"$kept"
sudo sed -i '' 's|</array>||' $file
run sudo $program service restart
has "a mistake: refused" "$out" "has a mistake"
sudo cp "$kept" $file
sudo plutil -convert binary1 $file
run sudo $program service restart
has "not written as XML: refused" "$out" "or is not written as XML"
sudo cp "$kept" $file
sudo chown "$me" $file
run sudo $program service restart
has "one that belongs to the person: refused" "$out" "must belong to its owner alone"
mend=$(echo "$out" | sed -n 's/^.*To put that right: //p' | head -n 1)
echo "   the command it gives: $mend"
run bash -c "$mend"
is "that command works" "$(owner $file)" "root:wheel 644"
sudo chmod 755 $file
run sudo $program service restart
has "one that is marked as a program: refused" "$out" "not marked as a program"
run bash -c "$mend"
sudo chgrp staff $file
run sudo $program service restart
has "one with another group: refused" "$out" "with nobody else's group"
run bash -c "$mend"
is "the command puts both right" "$(owner $file)" "root:wheel 644"
sudo chmod 777 $top
run sudo $program service restart
has "a folder that everyone can change: refused" "$out" "is not a folder that only the administrator can change"
sudo chmod 755 $top
sudo launchctl disable system/$label
run $program service status
has "turned off: status says so" "$out" "sudo $program service install"
run sudo $program service restart
has "turned off: a restart is refused" "$out" "the service is turned off"
is "and Fipni goes on running after all these" "$(pid)" "$before"
run sudo "$new" service install
is "install turns it on again" "$code" 0
run $program service status
has "status after that" "$out" "It starts with the computer."
rm "$kept"

echo "== it comes back after a crash"
before=$(pid)
if [ -z "$before" ]; then bad "Fipni does not run, so nothing can crash"; else sudo kill -9 "$before"; fi
for _ in $(seq 60); do
	now=$(pid)
	[ -n "$now" ] && [ "$now" != "$before" ] && [ "$(asked)" = 401 ] && break
	sleep 0.5
done
is "back by itself" "$(asked)" 401
if [ "$(pid)" = "$before" ]; then bad "it never crashed"; else ok "as another process"; fi

echo "== the messages"
sudo rm $log
run sudo $program service restart
is "a restart after the file was deleted" "$code" 0
is "it is made again" "$(owner $log)" "fipni:fipni 600"
sudo sh -c "dd if=/dev/zero bs=1048576 count=2 2>/dev/null >>$log"
run sudo $program service restart
run person backup # Fipni says so where it writes what goes wrong, which launchd opens apart
size=$(sudo stat -f %z $log)
if [ "$size" -gt 0 ] && [ "$size" -lt 100000 ]; then ok "a large file is emptied"; else bad "a large file: $size bytes now"; fi
has "and has the new messages" "$(sudo cat $log)" "Fipni is running at"
has "of both kinds" "$(sudo cat $log)" "backup made"
is "and nothing in between" "$(sudo cat $log | tr -cd '\000' | wc -c | tr -d ' ')" 0

echo "== lines of the person's own in the service file"
sudo plutil -insert Nice -integer 5 $file
sudo plutil -replace EnvironmentVariables.FIPNI_LANG -string es $file
sudo plutil -insert EnvironmentVariables.NOTE -string "a {" $file # launchd shows it among braces of its own
run sudo "$new" service install
is "install keeps them" "$code" 0
has "and says so" "$out" "It was left as it is"
run sudo $program service restart
is "restart" "$code" 0
is "launchd has read them" "$(ps -o nice= -p "$(pid)" | tr -d ' ')" 5
has "Fipni speaks Spanish now" "$(sudo cat $log)" "Fipni está funcionando en"
run $program service status
has "the data folder is still known" "$out" "Its data folder: $home/.fipni"

echo "== uninstall keeps the data"
run sudo $program service uninstall
is "uninstall" "$code" 0
has "says that the data is there" "$out" "$home, with the pages"
is "it is stopped" "$(pid)" ""
if loaded system; then bad "launchd still has it"; else ok "launchd does not know it any more"; fi
is "nothing answers" "$(asked)" 000
if [ -e $file ]; then bad "the service file is there"; else ok "the service file is gone"; fi
has "the changed one is kept, where launchd does not look" "$(sudo cat $top/$label.plist.old)" "<key>Nice</key>"
is "the program is there" "$(owner $program)" "root:wheel 755"
has "the data can still be read" "$(person agents 2>&1)" bot
run sudo $program service install
is "installed again" "$code" 0
has "with the data from before" "$(person agents 2>&1)" bot
sudo rm $file
run $program service status
has "its service file was deleted: status still shows that it runs" "$out" "It is running"
run sudo $program service uninstall
is "and uninstall works" "$code" 0
is "it is stopped" "$(pid)" ""
if loaded system; then bad "launchd still has it"; else ok "launchd does not know it any more"; fi
sudo rm -r $home
sudo ln -s /nowhere $home
run sudo $program service install
has "a link in the place of its folder: refused" "$out" "or it is a link"
sudo rm $home
run sudo $program service install
is "with its folder deleted and its user there" "$code" 0
is "the folder is made again" "$(owner $home)" "fipni:fipni 700"
run sudo $program service uninstall
is "uninstalled again" "$code" 0
left=$out

echo "== as one person (--just-me)"
mine=$HOME/.local/bin/fipni unit=$HOME/Library/LaunchAgents/$label.plist
my_pid() { pgrep -f "^$mine serve\$"; }
cp "$old" /tmp/fipni-any
chmod 755 /tmp/fipni-any
run sudo -u daemon env HOME=/tmp/fipni-nobody /tmp/fipni-any service install --just-me
has "for a user who is not logged in" "$out" "logged in at this Mac's screen"
if [ -e /tmp/fipni-nobody ]; then bad "something was made for that user"; else ok "nothing was made for that user"; fi
rm /tmp/fipni-any
if [ -e "$mine" ] || [ -e "$unit" ] || [ -e "$HOME/.fipni" ]; then
	bad "a Fipni of this person's is there already: this part was left out"
elif ! launchctl print "gui/$(id -u)" >/dev/null 2>&1; then
	bad "nobody is logged in at this Mac's screen: this part could not be tried"
else
	run "$old" service install --just-me --data ""
	has "an empty --data: refused" "$out" "--data needs the name of a folder"
	mkdir -m 500 "$HOME/.fipni" # Fipni starts, and cannot write there
	run "$old" service install --just-me
	is "a first start that fails" "$code" 1
	has "a first start that fails: says so" "$out" "and stopped again"
	has "a first start that fails: says why" "$out" "Its last messages:"
	chmod 700 "$HOME/.fipni"
	run "$old" service install --just-me
	is "install" "$code" 0
	has "the second try still shows the first steps" "$out" "Next, for the person"
	if [ -e "$HOME/Library/Logs/$label.plist.unfinished" ]; then bad "the mark of the first install is left"; else ok "nothing is left of the first try"; fi
	has "it warns" "$out" "WARNING: approvals are not protected."
	is "it asks for a key" "$(asked)" 401
	is "it runs as me" "$(user_of "$(my_pid)")" "$me"
	is "its folder is closed" "$(stat -f %Lp "$HOME/.fipni")" 700
	is "its messages are closed" "$(stat -f %Lp "$HOME/Library/Logs/fipni.log")" 600
	run "$mine" service status
	is "status" "$code" 0
	has "status warns too" "$out" "WARNING: approvals are not protected."
	has "status: starts at login" "$out" "It starts when you log in"
	run "$new" service install
	is "a newer program, without the option" "$code" 0
	is "it is in place" "$("$mine" version)" "$("$new" version)"
	if [[ $out == *"Next, for the person"* ]]; then bad "an upgrade shows the first steps" "$out"; else ok "an upgrade does not show the first steps"; fi
	run env FIPNI_DATA=/tmp/another "$new" service install --just-me
	has "with another folder in FIPNI_DATA: only an upgrade" "$out" "Nothing was changed."
	run "$mine" service restart
	is "restart" "$code" 0
	run sudo "$old" service install
	has "one under its own user next to it" "$out" "cannot be used"
	run "$mine" service uninstall
	is "uninstall" "$code" 0
	is "nothing answers" "$(asked)" 000
	if [ -d "$HOME/.fipni/pages" ] && [ -x "$mine" ] && [ ! -e "$unit" ]; then ok "only the service file is gone"; else bad "not only the service file is gone" "$(ls -ld "$HOME/.fipni" "$mine" "$unit" 2>&1)"; fi
	# All of this came from here: none of it was there before. Without it, this can run again.
	rm -rf "$HOME/.fipni" "$mine" "$HOME/Library/Logs/fipni.log"
fi

echo "== deleting the rest, with the commands that uninstalling gave"
echo "$left" | grep -E '^  sudo (dscl|rm) ' | while read -r line; do
	echo "      $line"
	bash -c "$line" </dev/null || echo "      it failed: $?"
done
sudo dscacheutil -flushcache
for _ in $(seq 25); do
	there || break
	sleep 0.2
done
nothing_made "after those"

echo "== somebody else's user, and somebody else's folder"
sudo mkdir -p $home
run sudo "$old" service install
has "a folder of somebody else's" "$out" "does not belong to a user called fipni"
sudo rmdir $home $top
for pair in "UniqueID 555" "PrimaryGroupID 20" "UserShell /bin/bash" "NFSHomeDirectory /Users/fipni"; do
	# shellcheck disable=SC2086 # two words on purpose
	sudo dscl . -create /Users/fipni $pair
done
for _ in $(seq 25); do
	id fipni >/dev/null 2>&1 && break
	sleep 0.2
done
run sudo "$old" service install
has "an ordinary user called fipni" "$out" "there is a user called fipni already"
if [ -e $top ] || [ -e $file ]; then bad "something was made" "$(ls -ld $top $file 2>&1)"; else ok "nothing was made"; fi
sudo dscl . -delete /Users/fipni

if [ $fails -gt 0 ]; then
	echo "$fails checks FAILED."
	exit 1
fi
echo "All checks passed."

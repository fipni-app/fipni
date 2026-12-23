# Uses "fipni service" for real on Windows: as the administrator, with a user of its own.
# What must work, and what must be refused, also for an ordinary user who plays the
# agent. The same as service-test.sh does on Linux and service-test-mac.sh on a Mac.
# GitHub runs it at every push, on a computer that is thrown away afterwards.
#
# ONLY FOR A COMPUTER THAT IS THROWN AWAY AFTERWARDS. It makes and deletes the service
# "fipni", the folders Fipni in "Program Files" and ProgramData with everything in them, a
# user and a rule of the firewall. So it starts only when FIPNI_THROWAWAY=yes is set and
# none of them is there.
#
# Usage: $env:FIPNI_THROWAWAY = 'yes'; pwsh scripts/service-test-windows.ps1 PROGRAM NEWER
#
# PROGRAM and NEWER are two builds of Fipni that give different versions. It needs
# PowerShell 7 with the administrator's rights.
param([string]$Old, [string]$New)

$ErrorActionPreference = 'Continue'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [Text.Encoding]::UTF8

$top = "$env:ProgramFiles\Fipni"
$home_ = "$env:ProgramData\Fipni" # $home is taken
$program = "$top\fipni.exe"; $data = "$home_\data"; $log = "$home_\fipni.log"
$key = 'HKLM:\SYSTEM\CurrentControlSet\Services\fipni'
$agent = 'fipni-agent'
$public = "$env:PUBLIC\fipni-test" # a folder that both users can use

function Find-User { net.exe user $agent *>$null; $LASTEXITCODE -eq 0 }
function Find-Any { (Test-Path $top) -or (Test-Path $home_) -or (Test-Path $key) -or (Find-User) }

$administrator = $IsWindows -and ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if ($env:FIPNI_THROWAWAY -ne 'yes' -or -not $administrator -or -not $Old -or -not $New -or -not (Test-Path $Old) -or -not (Test-Path $New)) {
	Get-Content $PSCommandPath | Select-Object -First 14 | ForEach-Object { $_ -replace '^# ?', '' }
	exit 2
}
if (Find-Any) {
	'Fipni, or a part of it, is on this computer already. Nothing was done.'
	exit 2
}
$Old = (Resolve-Path $Old).Path; $New = (Resolve-Path $New).Path
$env:FIPNI_LANG = 'en'
$env:FIPNI_DATA = $null

$script:fails = 0
$script:out = ''
$script:code = 0
$script:asked = 0
function Ok($title) { "   ok: $title" }
# Bad says what is wrong. When the last command failed, what it said is the reason most of the
# time. What one said that worked is not shown: it may be an agent's code, and GitHub's logs are public.
function Bad($title, $text) {
	"   FAILED: $title"
	if (-not $text -and $code -ne 0) { $text = "the last command ended with $code and said:`n$out" }
	if ($text) { ("$text" -split "`r?`n" | Select-Object -First 30 | ForEach-Object { "      $_" }) -join "`n" }
	$script:fails++
}
# Has TITLE TEXT PART: PART must be in TEXT. HasNot: it must not. Is TITLE GOT WANT: they must be equal.
function Has($title, $text, $part) { if ("$text".Contains($part)) { Ok $title } else { Bad "$title (no `"$part`")" $text } }
function HasNot($title, $text, $part) { if ("$text".Contains($part)) { Bad "$title (`"$part`")" $text } else { Ok $title } }
function Is($title, $got, $want) { if ("$got" -ceq "$want") { Ok $title } else { Bad "${title}: got `"$got`", want `"$want`"" } }
function Join-Lines($lines) { (@($lines) | ForEach-Object { "$_" }) -join "`n" }
# Run PROGRAM ARGUMENTS...: what it printed in $out, and how it ended in $code.
function Run {
	$file = $args[0]
	$rest = @($args | Select-Object -Skip 1)
	$script:out = Join-Lines (& $file @rest 2>&1)
	$script:code = $LASTEXITCODE
}
# Person ARGUMENTS...: what a person types, in the folder of the installed program.
function Person {
	Push-Location $top
	$script:out = Join-Lines (& .\fipni @args 2>&1)
	$script:code = $LASTEXITCODE
	Pop-Location
}
# Agent LINE: a line of cmd's, run by the ordinary user. The user's own window writes the
# answer to files, as this one cannot read it, and may not ask how it ended. Each line has
# files of its own: cmd reads its file while it runs.
function Agent($line) {
	$script:asked++
	$at = "$public\$asked"
	Set-Content "$at.cmd" "@echo off`r`ncd /d $public`r`nset FIPNI_LANG=en`r`n$line >$at.out 2>&1 <nul`r`necho %errorlevel% >$at.tmp`r`nren $at.tmp $asked.code" -Encoding ascii
	Start-Process "$env:SystemRoot\System32\cmd.exe" -ArgumentList '/d', '/c', "$at.cmd" -Credential $credential -WorkingDirectory $public -WindowStyle Hidden
	if (Until 60 { Test-Path "$at.code" }) {
		$script:code = [int](Get-Content "$at.code" -Raw).Trim()
	} else {
		$script:code = 124 # it did not start, or runs for more than a minute
	}
	$script:out = Get-Content "$at.out" -Raw -Encoding utf8 -ErrorAction Ignore
}
# Opens is a line for the agent that opens one file. Not cmd's own "type": that looks for the
# name in the folder first, so it fails in a closed folder also when the file is open to all.
function Opens($path) { "curl.exe -q -sS -o NUL file:///$($path.Replace('\', '/'))" }
# Service is what Windows says about it, and not Fipni.
function Service { Get-CimInstance Win32_Service -Filter "Name='fipni'" }
function ServicePid { $s = Service; if ($s -and $s.ProcessId) { $s.ProcessId } else { '' } }
function Asked { curl.exe -s -m 5 -o NUL -w '%{http_code}' http://127.0.0.1:8765/api/v1/pages }
# Until SECONDS CONDITION waits for something, and says whether it came.
function Until($seconds, [scriptblock]$condition) {
	$end = (Get-Date).AddSeconds($seconds)
	while (-not (& $condition)) {
		if ((Get-Date) -gt $end) { return $false }
		Start-Sleep -Milliseconds 300
	}
	$true
}
# Halt stops the service in Windows' own way, and waits until its program is gone too: Windows
# calls a service stopped a moment before that.
function Halt {
	Stop-Service fipni
	$null = Until 15 { -not (Get-Process fipni -ErrorAction Ignore) }
}
# Log is what Fipni wrote, also while it writes more.
function Log {
	$f = [IO.File]::Open($log, 'Open', 'Read', 'ReadWrite')
	try { ([IO.StreamReader]::new($f, [Text.Encoding]::UTF8)).ReadToEnd() } finally { $f.Dispose() }
}
function Stopped { ([regex]::Matches((Log), '(?m)^Fipni stopped\.')).Count }
function NothingMade($title) {
	if ((Test-Path $top) -or (Test-Path $home_) -or (Test-Path $key)) {
		Bad "${title}: something was made" (Get-Item $top, $home_, $key -ErrorAction Ignore | Out-String)
	} else { Ok "${title}: nothing was made" }
}
# Lists shows who may do what with a folder, in numbers: the names are translated.
function Lists($path) { (Get-Acl $path).Sddl }

'== this computer'
Get-CimInstance Win32_OperatingSystem | ForEach-Object { "$($_.Caption) $($_.Version) $($_.OSArchitecture)" }
whoami.exe
Lists "$env:SystemDrive\"
Lists $env:ProgramFiles
Lists $env:ProgramData

# The agent: an ordinary user. The password is made here, is shown nowhere, and is gone
# with the user.
$null = New-Item -ItemType Directory $public -Force
icacls.exe $public /grant '*S-1-5-32-545:(OI)(CI)M' | Out-Null
$letters = [char[]]((48..57) + (65..90) + (97..122))
$secret = (-join (1..10 | ForEach-Object { $letters | Get-SecureRandom })) + 'aA1!' # with more than 14, net.exe asks
net.exe user $agent $secret /add | Out-Null
$credential = [pscredential]::new("$env:COMPUTERNAME\$agent", (ConvertTo-SecureString $secret -AsPlainText -Force))
$secret = $null
Set-Service seclogon -StartupType Manual
Start-Service seclogon
Copy-Item $Old "$public\any.exe"
Agent 'whoami /groups'
Is 'the ordinary user can run commands' $code 0
if ($code -ne 0) { $out; exit 1 }
Has 'and is one of the users' $out 'S-1-5-32-545'
HasNot 'and is no administrator' $out 'S-1-5-32-544'

'== refused, with nothing changed'
Agent '.\any.exe service install'
Is 'an ordinary user: fails' $code 1
Has 'an ordinary user: says how' $out "This needs the administrator."
Has 'an ordinary user: the command' $out "& '$public\any.exe' service install"
NothingMade 'an ordinary user'
Run $Old service install --just-me
Is '--just-me: fails' $code 1
Has '--just-me' $out '--just-me does not work on Windows yet'
Run $Old service install --data C:\x
Has '--data' $out '--data goes only with --just-me'
Run $Old service status
Is 'status with nothing installed: fails' $code 1
Has 'status with nothing installed' $out 'not installed'
foreach ($word in 'restart', 'uninstall') {
	Run $Old service $word
	Is "$word with nothing installed: fails" $code 1
	Has "$word with nothing installed" $out 'not installed'
}
$other = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 8765)
$other.Start()
Run $Old service install
Is 'an address in use: fails' $code 1
Has 'an address in use: says so' $out '127.0.0.1:8765 cannot be used'
$other.Stop()
NothingMade 'an address in use'

Agent "mkdir $home_"
Is 'anybody can make a folder there' $code 0
Run $Old service install
Is 'a folder that somebody else made: fails' $code 1
Has 'a folder that somebody else made' $out 'somebody other than the administrators made it or can change it'
Is 'and it is left alone' (Test-Path $top) False
Remove-Item -Recurse $home_
$null = New-Item -ItemType Directory $home_ # with the rights that every folder there gets
Run $Old service install
Has 'a folder that others can add to' $out 'somebody other than the administrators made it or can change it'
Remove-Item -Recurse $home_
$null = New-Item -ItemType Junction $home_ -Target "$env:SystemRoot\Temp"
Run $Old service install
Has 'a link in its place' $out 'or it is a link'
(Get-Item $home_ -Force).Delete()
$null = New-Item -ItemType Directory $top
icacls.exe $top /grant '*S-1-5-32-545:(OI)(CI)M' | Out-Null
Run $Old service install
Has "a folder for the program that others can change" $out 'is not a folder that only the administrator can change'
Remove-Item -Recurse $top
NothingMade 'after these'

'== install'
Run $Old service install
Is 'install' $code 0
if ($code -ne 0) {
	$out
	Service | Format-List * | Out-String
	sc.exe qc fipni
	Lists $top; Lists $home_; Lists $program
	Get-ChildItem -Recurse $home_ | Out-String
	if (Test-Path $log) { Log }
	Get-WinEvent -FilterHashtable @{ LogName = 'System'; ProviderName = 'Service Control Manager' } -MaxEvents 10 | Format-List TimeCreated, Message | Out-String
	exit 1
}
$out
Has 'it says where it listens' $out '127.0.0.1:8765'
Has 'it says what to type next' $out '.\fipni web password'
Has 'it warns about agents of an administrator' $out 'WARNING: approvals are protected only from agents that run under an ordinary account.'
HasNot 'nobody else can change the program' $out 'approvals are not protected'
$s = Service
Is 'its user' $s.StartName 'NT SERVICE\fipni'
Is 'it starts with the computer' $s.StartMode 'Auto'
Is 'what it starts' $s.PathName "`"$program`" serve"
$owner = Get-CimInstance Win32_Process -Filter "ProcessId=$(ServicePid)" | Invoke-CimMethod -MethodName GetOwner
Is 'it runs as that user' "$($owner.Domain)\$($owner.User)" 'NT SERVICE\fipni'
$sid = (New-Object Security.Principal.NTAccount 'NT SERVICE\fipni').Translate([Security.Principal.SecurityIdentifier]).Value
Is "the number of its user" $sid 'S-1-5-80-668240058-175548961-4087268691-240791387-2092246897'

Has "who may do what in its folder" (Lists $home_) "O:BA"
foreach ($line in '(A;OICI;FA;;;SY)', '(A;OICI;FA;;;BA)', '(A;OICI;RC;;;OW)', "(A;;0x1201bf;;;$sid)", "(A;OICIIO;0x1301bf;;;$sid)") { Has "its folder: $line" (Lists $home_) $line }
Is 'and nobody else' ([regex]::Matches((Lists $home_), '\(').Count) 5
Has "the program's folder" (Lists $top) '(A;OICI;0x1200a9;;;WD)'
Is 'and nobody else' ([regex]::Matches((Lists $top), '\(').Count) 4
Has 'the program is the administrators''' (Lists $program) 'O:BA'
Is 'it asks for a key' (Asked) 401
Has 'its messages can be read' (Log) 'Fipni is running at'
Has 'its data is where it should be' (Log) $data
HasNot 'approvals are protected' (Log) 'not protected'
Is 'the backups are next to the data' (Test-Path "$home_\data-backups") True

'== what the agent can and cannot do'
foreach ($line in "dir $home_", (Opens $log), "dir $data", (Opens "$data\fipni.db"), "echo x >>`"$program`"", "ren `"$program`" x.exe", "del /f `"$program`"",
	"echo x >`"$top\x.dll`"", "echo x >$home_\x", "ren $home_ x", "icacls $home_ /grant ${agent}:F", 'sc stop fipni', 'sc config fipni start= disabled', 'sc delete fipni',
	"sc config fipni binPath= C:\x.exe", "taskkill /f /pid $(ServicePid)") {
	Agent "($line)"
	$left = (Test-Path $program) -and (Test-Path $log) -and -not (Test-Path "$top\x.dll") -and -not (Test-Path "$home_\x") -and (ServicePid)
	if (($code -ne 0 -or "$out" -match 'denied') -and $left) { Ok "refused: $line" } else { Bad "it can: $line (exit $code)" $out }
}
Agent "`"$program`" approvals"
Is 'see the approvals: fails' $code 1
Has 'see the approvals' $out 'denied'
Agent "`"$program`" service status"
Is 'status as an ordinary user' $code 0
Has 'status: runs' $out 'It is running, since 2'
Has 'status: starts by itself' $out 'It starts with the computer.'
Has 'status: where the messages are' $out 'Get-Content "'
foreach ($word in 'restart', 'uninstall', 'install') {
	Agent "`"$program`" service $word"
	Is "$word as an ordinary user: fails" $code 1
	Has "$word as an ordinary user: says how" $out "& '$program' service $word"
}
$is = ServicePid
Run $Old service install
Has 'the same program again' $out 'Nothing was changed.'
Is 'the same program again: not restarted' (ServicePid) $is

"== the person's commands, and an upgrade"
$env:FIPNI_DATA = "$public\another" # which an agent may have set
Person invite bot
Is 'invite, in the folder of the program' $code 0
Is 'and nothing is made in the folder that a variable names' (Test-Path $env:FIPNI_DATA) False
$env:FIPNI_DATA = $null
$stops = Stopped
Run $New service install
Is 'a newer program' $code 0
Is 'it is in place' (& $program version) (& $New version)
if ((ServicePid) -eq $is) { Bad 'still the old process' } else { Ok 'started again' }
Is 'the old one ended cleanly' (Stopped) ($stops + 1)
Is 'and is gone' (Get-ChildItem $top -Force).Count 1
Person agents
Has 'the data stayed' $out 'bot'
# An upgrade that was stopped after the newer program took its place, before the restart.
$is = ServicePid
Rename-Item $program .fipni-was-1
Copy-Item $Old $program
Run $Old service install
if ((ServicePid) -eq $is) { Bad 'the program was put there, and the one from before still runs' $out } else { Ok 'an upgrade that was stopped halfway goes on' }
Is 'and leaves nothing' (Get-ChildItem $top -Force).Count 1
icacls.exe $program /grant '*S-1-5-32-545:M' | Out-Null
Run $Old service install
Is 'a program that others can change' $code 0
HasNot 'is replaced' (Lists $program) ';;;BU)'

'== settings'
Person setup apply --backup-every 12h
Is 'setup' $code 0
Has 'it says how to restart' $out '.\fipni service restart'
Person service restart
Is 'restart: Fipni can read what the administrator made' $code 0
$is = ServicePid
$kept = Get-Content "$data\config.json" -Raw
Set-Content "$data\config.json" ($kept -replace 'backup_every', 'backup_evry')
Person service restart
Is 'a mistake in the settings: fails' $code 1
Has 'a mistake in the settings: refused' $out 'backup_evry'
Remove-Item "$data\config.json"
$null = New-Item -ItemType SymbolicLink "$data\config.json" -Target "$env:SystemRoot\win.ini"
Person service restart
Has 'a link in place of the settings: refused' $out 'is not an ordinary file'
Is 'and Fipni goes on running after these' (ServicePid) $is
(Get-Item "$data\config.json" -Force).Delete()
Halt
Rename-Item $data data-moved
$null = New-Item -ItemType Junction $data -Target $env:SystemRoot
Person service restart
Has 'a link in place of the data folder: refused' $out 'follows no link that leads out of'
(Get-Item $data -Force).Delete()
Rename-Item "$home_\data-moved" data
Set-Content "$data\config.json" $kept -NoNewline
foreach ($n in 1..3) {
	Person service restart
	Is 'a restart right after another' $code 0
}

'== a stop that somebody asked for'
Halt
Is 'it is stopped' (Service).State 'Stopped'
Is 'nothing answers' (Asked) '000'
Start-Sleep 13 # Windows would start one that failed after 10 seconds
Is 'and it stays stopped' (Service).State 'Stopped'
Run $program service status
Is 'status: fails' $code 1
Has 'status says so' $out 'It is NOT running.'
Set-Service fipni -StartupType Disabled
Run $program service status
Has 'turned off: status says so' $out '.\fipni service install'
Person service restart
Has 'turned off: a restart is refused' $out 'the service is turned off'
Run $Old service install
Is 'install turns it on again' $code 0
Is 'it starts with the computer' (Service).StartMode 'Auto'

'== it comes back after a crash, and after an error'
$is = ServicePid
if (-not $is) { Bad 'Fipni does not run, so nothing can crash' } else { taskkill.exe /f /pid $is | Out-Null }
Is 'back by itself' (Until 45 { (ServicePid) -and (ServicePid) -ne $is -and (Asked) -eq 401 }) True
# Now it ends by itself each time: it says why, and Windows starts it again.
Set-Content "$data\config.json" '{"listenn":""}'
taskkill.exe /f /pid (ServicePid) | Out-Null
Is 'it says why it cannot start, and tries again' (Until 60 { ([regex]::Matches((Log), 'listenn')).Count -ge 2 }) True
$null = Until 10 { -not (ServicePid) }
Run $program service status
Has 'status says so' $out 'the computer tries again every few seconds'
Set-Content "$data\config.json" $kept -NoNewline
Is 'back by itself, once the mistake is gone' (Until 45 { (Asked) -eq 401 }) True

'== the messages'
Halt
Remove-Item $log
Person service restart
Is 'a restart after the file was deleted' $code 0
Is 'it is made again, and closed' ([regex]::Matches((Lists $log), '\(').Count) 4
Halt
[IO.File]::AppendAllText($log, 'x' * 2MB)
Person service restart
Person backup
Is 'a backup' $code 0
$size = (Get-Item $log).Length
if ($size -gt 0 -and $size -lt 100000) { Ok 'a large file is emptied' } else { Bad "a large file: $size bytes now" }
Has 'and has the new messages' (Log) 'Fipni is running at'
Is 'and nothing in between' (Log).Contains([string][char]0) False

'== the network, the firewall, and backups elsewhere'
$elsewhere = "$env:SystemDrive\fipni-backups"
$null = New-Item -ItemType Directory $elsewhere
Run icacls.exe $elsewhere /inheritance:r /grant 'NT SERVICE\fipni:(OI)(CI)M' '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-18:(OI)(CI)F'
Is "the guide's command for a backup folder" $code 0
Person setup apply --network-listen 0.0.0.0:8766 --backup-dir $elsewhere
Is 'setup' $code 0
Person service restart
Is 'restart' $code 0
Has 'it listens for other computers' $out '0.0.0.0:8766'
$line = "$("$out" -split "`r?`n" | Where-Object { $_ -match '^\s+netsh ' })".Trim()
"      $line"
Has 'it gives a command for the firewall' $line 'localport=8766'
if ($line) { Invoke-Expression $line }
$rule = Get-NetFirewallRule -DisplayName Fipni -ErrorAction Ignore
Is 'and lets others in to that port alone' ($rule | Get-NetFirewallPortFilter).LocalPort 8766
Is 'and to that program alone' ($rule | Get-NetFirewallApplicationFilter).Program $program
$rule | Remove-NetFirewallRule
Person backup
Is 'a backup there' $code 0
Is 'it is there' ((Get-ChildItem $elsewhere).Count -gt 0) True
Agent "dir $elsewhere"
if ($code -ne 0) { Ok 'the agent cannot see it' } else { Bad 'the agent can see it' $out }
Set-Content "$data\config.json" $kept -NoNewline

'== a service that the person changed'
sc.exe failure fipni reset= 86400 actions= restart/60000 | Out-Null
$set = (Get-ItemProperty $key).Environment -replace 'FIPNI_LANG=en', 'FIPNI_LANG=es'
Set-ItemProperty $key Environment ([string[]]$set)
Run $New service install
Is 'install keeps it' $code 0
Has 'and says so' $out 'It was left as it is'
Has 'Fipni speaks Spanish now' (Log) 'Fipni está funcionando en'
Has 'it is as it was' (sc.exe qfailure fipni | Out-String) '60000'
Run $program service status
Has 'the data folder is still known' $out "Its data folder: $data"

'== its folder was opened to others'
Run icacls.exe $home_ /grant "${agent}:(OI)(CI)RX" # what is in it gets this from the folder
Agent (Opens $log)
Is 'the agent can look into it' $code 0
Run $New service install
Is 'install closes it' $code 0
foreach ($path in $log, "$data\fipni.db") {
	Agent (Opens $path)
	if ($code -ne 0) { Ok "the agent cannot open $path any more" } else { Bad "the agent still can open $path" }
}
Run icacls.exe $home_ /grant "${agent}:(OI)(CI)F" /T
Run $New service install
Has 'others can change it: refused' $out 'somebody other than the administrators made it or can change it'
Run icacls.exe $home_ /remove:g $agent /T
Is "the guide's command closes it" $code 0
Run $New service install
Is 'and then install works' $code 0
Set-Content "$public\moved.txt" 'x' # a file keeps the rights of the place it is moved from
Move-Item "$public\moved.txt" "$data\moved.txt"
Agent (Opens "$data\moved.txt")
Is 'the agent can open a file that was moved there' $code 0
$is = ServicePid
Person service restart
Is 'a restart: refused' $code 1
Has 'it says which file' $out "can open $data\moved.txt"
Is 'and Fipni goes on running' (ServicePid) $is
$line = "$out" -replace '(?s)^.*in this window: ', ''
"      $line"
if ($line.StartsWith('icacls ')) { Invoke-Expression $line | Out-Null }
Person service restart
Is 'and then a restart does' $code 0
Agent (Opens "$data\moved.txt")
if ($code -ne 0) { Ok 'the agent cannot open it any more' } else { Bad 'the agent still can' $out }
Remove-Item "$data\moved.txt"

'== uninstall keeps the data'
# As a window that shows the service. ServiceHandle opens a new one each time it is asked for,
# and only that one can be closed: closing what Get-Service gave leaves it open.
$window = (Get-Service fipni).ServiceHandle
Run $program service uninstall
Is 'uninstall while a window looks at the service: fails' $code 1
Has 'it says why' $out 'some window looks at it'
$window.Dispose()
Is 'it goes once the window is closed' (Until 20 { -not (Test-Path $key) }) True
Has 'the changed one is written down' (Get-Content "$home_\fipni.old" -Raw) 'Restart=1m0s'
Run $New service install
Is 'installed again' $code 0
Person agents
Has 'with the data from before' $out 'bot'
Run $program service uninstall
Is 'uninstall' $code 0
Has 'says that the data is there' $out "$home_, with the pages"
$rest = "$out" -split "`r?`n" | Where-Object { $_ -match '^  (cd|Remove-Item) ' }
Is 'Windows does not know it any more' (Test-Path $key) False
Is 'nothing answers' (Asked) '000'
Is 'the program is there' (Test-Path $program) True
Person agents
Has 'the data can still be read' $out 'bot'

'== a first start that fails'
Remove-Item -Recurse $data
$null = New-Item -ItemType Directory $data
Set-Content "$data\fipni.db" 'this is no database, and Fipni cannot start with it'
Run $New service install
Is 'it fails' $code 1
Has 'it says so' $out 'and stopped again'
Has 'it says why' $out 'Its last messages:'
Run $program service uninstall
Is 'uninstall works all the same' $code 0

'== deleting the rest, with the lines that uninstalling gave'
$rest
Push-Location $top
foreach ($line in $rest) { Invoke-Expression "$line -ErrorAction Stop".Replace('cd \ -ErrorAction Stop', 'cd \') }
Pop-Location
NothingMade 'after those'
'what is in the folder for users:'
Get-ChildItem $env:SystemDrive\Users -Force | ForEach-Object { "      $($_.Name)" }
net.exe user $agent /delete | Out-Null
Remove-Item -Recurse $public, $elsewhere

if ($fails -gt 0) {
	"$fails checks FAILED."
	exit 1
}
'All checks passed.'

# Installs a trial release for real on Windows, as the guide says (docs/install.md): the
# one-line command, in Windows' own PowerShell and in PowerShell 7, then the commands that it
# prints, then an invite, the key for it and a first page. No agent's program is tried: the page
# is saved over REST. The files come from this computer itself, under the same addresses as on
# GitHub. The same as install-test.sh does on Linux and a Mac. GitHub runs it at every push, on a
# computer that is thrown away afterwards.
#
# ONLY FOR A COMPUTER THAT IS THROWN AWAY AFTERWARDS: it installs Fipni as a service, and
# leaves the data there. So it starts only when FIPNI_THROWAWAY=yes is set and no Fipni is
# installed.
#
# Never print what "invite" says, nor the key: GitHub's logs are public.
#
# Usage: $env:FIPNI_THROWAWAY = 'yes'; pwsh scripts/install-test.ps1 FOLDER VERSION
#
# FOLDER is what scripts/release.sh made for VERSION. It needs PowerShell 7 with the
# administrator's rights, and python.
param([string]$Files, [string]$Version)

$ErrorActionPreference = 'Stop'
$program = "$env:ProgramFiles\Fipni\fipni.exe"
if ($env:FIPNI_THROWAWAY -ne 'yes' -or -not $IsWindows -or -not $Version -or -not $Files -or -not (Test-Path "$Files/SHA256SUMS")) {
	Get-Content $PSCommandPath | Select-Object -First 17 | ForEach-Object { $_ -replace '^# ?', '' }
	exit 2
}
if ((Test-Path "$env:ProgramFiles\Fipni") -or (Test-Path "$env:ProgramData\Fipni")) {
	'Fipni, or a part of it, is on this computer already. Nothing was done.'
	exit 2
}
$env:FIPNI_LANG = 'en'; $env:FIPNI_DATA = $null; $env:FIPNI_VERSION = $null
$script:fails = 0
function Ok($title) { "   ok: $title" }
function Bad($title, $text) {
	"   FAILED: $title"
	if ($text) { ("$text" -split "`r?`n" | Select-Object -First 30 | ForEach-Object { "      $_" }) -join "`n" }
	$script:fails++
}
# Has: PART must be in TEXT, however its lines are broken. Windows' own PowerShell breaks an error in the middle of a word.
function Has($title, $text, $part) { if (("$text" -replace '\s').Contains(($part -replace '\s'))) { Ok $title } else { Bad "$title (no `"$part`")" $text } }
function Is($title, $got, $want) { if ("$got" -ceq "$want") { Ok $title } else { Bad "${title}: got `"$got`", want `"$want`"" } }
function Names { (Get-ChildItem -Force | ForEach-Object Name) -join ' ' }

# Of gives the program (its number) that has a window of this kind, or 0.
$null = Add-Type -Namespace Fipni -Name Window -MemberDefinition @'
[DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern IntPtr FindWindow(string kind, string title);
[DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, out uint program);
public static uint Of(string kind) { uint program = 0; GetWindowThreadProcessId(FindWindow(kind, null), out program); return program; }
'@

$work = Join-Path ([IO.Path]::GetTempPath()) "fipni-install-$PID"
# Two sites like GitHub's: one with the release as it is, and one where a byte of the archive
# was changed on the way.
foreach ($site in 'good', 'bad') {
	$null = New-Item -ItemType Directory "$work\$site\latest", "$work\$site\download"
	Copy-Item -Recurse $Files "$work\$site\latest\download"
	Copy-Item -Recurse $Files "$work\$site\download\$Version"
}
$zip = "$work\bad\download\$Version\fipni-$Version-windows-amd64.zip"
$bytes = [IO.File]::ReadAllBytes($zip); $bytes[4000000] = $bytes[4000000] -bxor 1; [IO.File]::WriteAllBytes($zip, $bytes)

$port = Get-Random -Minimum 20000 -Maximum 40000
$server = Start-Process python -ArgumentList '-m', 'http.server', $port, '--bind', '127.0.0.1', '--directory', "`"$work`"" -PassThru -NoNewWindow -RedirectStandardError "$work\log" -RedirectStandardOutput "$work\log2"
# OneLine SHELL SITE: the line of the guide, with this computer in GitHub's place.
function OneLine($shell, $site) {
	$env:FIPNI_DOWNLOADS = "http://127.0.0.1:$port/$site"
	$script:out = (& $shell -NoProfile -NonInteractive -Command "irm $env:FIPNI_DOWNLOADS/latest/download/install.ps1 | iex" 2>&1 | ForEach-Object { "$_" }) -join "`n"
	$script:code = $LASTEXITCODE
}
try {
	for ($i = 0; $i -lt 50; $i++) {
		try { $null = Invoke-WebRequest "http://127.0.0.1:$port/"; break } catch { Start-Sleep -Milliseconds 200 }
	}
	$ErrorActionPreference = 'Continue'
	foreach ($shell in 'powershell', 'pwsh') {
		$null = New-Item -ItemType Directory "$work\$shell"
		Set-Location "$work\$shell"
		"== ${shell}: a download that was changed on the way"
		OneLine $shell 'bad'
		Is 'it fails' $code 1
		Has 'it says why' $out 'THE CHECKSUM IS WRONG'
		Is 'nothing is left' (Names) ''
		"== ${shell}: the one line"
		OneLine $shell 'good'
		Is 'it works' $code 0
		$out -split "`n" | ForEach-Object { "      $_" }
		Is 'one new folder' (Names) "fipni-$Version"
		Is 'the program and its version' (& ".\fipni-$Version\fipni.exe" version) "Fipni version $Version"
		foreach ($file in 'LICENSE', 'NOTICES', 'README.md', 'docs\own-user.md', 'docs\es\own-user.md') {
			if (Test-Path ".\fipni-$Version\$file") { Ok "it has $file" } else { Bad "it has no $file" }
		}
	}

	'== the icon'
	$tray = ".\fipni-$Version\fipni-tray.exe"
	# What it says goes to a file here. Otherwise it would open a window and wait for somebody.
	$icon = Start-Process $tray -PassThru -RedirectStandardError "$work\said"
	Start-Sleep 5
	$said = Get-Content -Raw "$work\said"
	if ($icon.HasExited -and "$said" -like '*started as the administrator*') {
		'   NOT TRIED: this is the window of an administrator who has an ordinary one too. The icon does not start here, and says so.'
	} else {
		if ($icon.HasExited) { Bad "it ended at once, with $($icon.ExitCode)" $said } else { Ok 'it starts, and stays' }
		# That alone says little: it also stays while it waits for a taskbar. It makes a window that
		# nobody sees, for what is done with the icon, only when it has found one.
		if ([Fipni.Window]::Of('Shell_TrayWnd') -eq 0) {
			'   NOT SEEN: this computer has no taskbar, so there is no icon either. A person has to look at that.'
		} else {
			Is 'it shows an icon' ([Fipni.Window]::Of('SystrayClass')) $icon.Id
		}
		$second = Start-Process $tray -PassThru -RedirectStandardError "$work\said2"
		if ($second.WaitForExit(10000)) { Is 'a second one sees the first, and ends' $second.ExitCode 0 } else { Bad 'there are two'; $second.Kill() }
		Has 'it says so' (Get-Content -Raw "$work\said2") 'The icon is there already.'
		$left = @(Get-Process | Where-Object { $_.MainWindowHandle -ne 0 -and $_.ProcessName -like 'fipni*' })
		Is 'there is no window of it' $left.Count 0
		if (-not $icon.HasExited) { $icon.Kill() }
		$null = $icon.WaitForExit(10000)
	}

	'== the commands that it printed'
	# The two lines that are set in, typed as they stand, in Windows' own PowerShell.
	$commands = @($out -split "`r?`n" | Where-Object { $_ -match '^  \S' })
	Is 'there are two' $commands.Count 2
	Has 'the second installs it' $commands[1] '.\fipni.exe service install'
	Set-Location $env:SystemRoot # where an administrator's window opens
	$out = (& powershell -NoProfile -NonInteractive -Command (($commands -join '; ') + '; exit $LASTEXITCODE') 2>&1 | ForEach-Object { "$_" }) -join "`n"
	$code = $LASTEXITCODE
	if ($code -eq 0) { Ok 'they work' } else { Bad "they end with $code" $out }
	Has 'Fipni runs' $out 'Fipni is running.'
	Is 'the installed program' (& $program version) "Fipni version $Version"
	Is 'it answers, and asks for a key' (curl.exe -s -m 5 -o NUL -w '%{http_code}' http://127.0.0.1:8765/api/v1/pages) 401

	'== an agent, and its first page'
	$guide = @(Get-Content "$work\pwsh\fipni-$Version\docs\install.md" -Encoding utf8)
	$typed = 'cd "C:\Program Files\Fipni"', '.\fipni invite my-agent'
	foreach ($line in $typed) { if ($guide -ccontains $line) { Ok "the guide has: $line" } else { Bad "the guide does not have: $line" } }
	$invited = @(& powershell -NoProfile -NonInteractive -Command (($typed -join '; ') + '; exit $LASTEXITCODE') 2>&1 | ForEach-Object { "$_" })
	Is 'it makes an invite' $LASTEXITCODE 0
	# Its lines that are set in: the code alone, and the command that asks for it.
	$env:FIPNI_TEST_CODE = "$($invited -match '^    \S+$')".Trim()
	$connect = "$($invited -match '^    .* connect ')".Trim() + ' --for claude'
	Is 'the command that it printed' $connect "& '$program' connect --url http://127.0.0.1:8765 --save ~/my-agent.key --for claude"
	$out = (& powershell -NoProfile -NonInteractive -Command "`$env:FIPNI_TEST_CODE | $connect; exit `$LASTEXITCODE" 2>&1 | ForEach-Object { "$_" }) -join "`n"
	Is 'it works' $LASTEXITCODE 0
	$env:FIPNI_TEST_CODE = $null
	Has 'the key works' $out 'The key works at http://127.0.0.1:8765, for MCP and for REST.'
	Has 'it says what to paste' $out 'claude mcp add'
	$headers = @{ Authorization = "Bearer $((Get-Content -Raw "$HOME\my-agent.key").Trim())" }
	$page = @{ path = 'notes/first-page'; title = 'First page'; content = 'hello' } | ConvertTo-Json
	$saved = Invoke-RestMethod http://127.0.0.1:8765/api/v1/pages -Method Post -Headers $headers -ContentType 'application/json' -Body $page
	Is 'a page is saved' $saved.revision 1
	$there = Invoke-RestMethod http://127.0.0.1:8765/api/v1/pages/notes/first-page -Headers $headers
	Is 'it is there' $there.content 'hello'
	Is 'its owner' $there.owner 'my-agent'
	Remove-Item "$HOME\my-agent.key" -ErrorAction SilentlyContinue

	'== taking it off'
	$out = (& $program service uninstall 2>&1 | ForEach-Object { "$_" }) -join "`n"
	if ($LASTEXITCODE -eq 0) { Ok 'it can be taken off' } else { Bad 'it cannot be taken off' $out }
} catch {
	# An error leaves the "try" and all the checks after it. Uncounted, they would seem to have passed.
	Bad "it stopped at line $($_.InvocationInfo.ScriptLineNumber): $($_.Exception.Message -replace 'fipni_\w+', '(hidden)')"
} finally {
	Stop-Process -Id $server.Id -Force -ErrorAction SilentlyContinue
	$null = $server.WaitForExit(10000)
	Set-Location $env:SystemRoot # a folder that somebody is in cannot be deleted
	Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}
if ($fails -gt 0) { "$fails checks FAILED."; exit 1 }
'All checks passed.'
exit 0

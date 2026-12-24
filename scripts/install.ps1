# Gets a ready-made Fipni for Windows: downloads it, checks it, and unpacks it into a new
# folder, fipni-VERSION, right where you are. It installs nothing, starts nothing and needs no
# administrator. At the end it shows the command that installs Fipni, for you to type.
#
#   irm https://github.com/fipni-app/fipni/releases/latest/download/install.ps1 | iex
#
# Another version than the newest: type $env:FIPNI_VERSION = 'v0.1.0' first.
# In Spanish: type $env:FIPNI_LANG = 'es' first.
#
# The check: the release has a list of checksums (SHA-256), and the download must be the file
# that the list describes. That finds a download that is damaged or was exchanged. It does not
# help against someone who can change the release itself, list and all.
#
# When anything is wrong, it says so, stops, and leaves nothing behind.
# The guide: https://github.com/fipni-app/fipni/blob/main/docs/install.md
# On Linux and a Mac it is another script, install.sh.
#
# For whoever changes this file: Windows PowerShell 5.1 reads a download letter by letter in an
# old alphabet, so only ASCII may be in here. The Spanish letters are written as in a web page
# (&oacute;). And never "exit": it would close the person's window.

# All of it is one block, so a script that arrived only in part does nothing, and nothing of it
# stays in the window.
& {
	$ErrorActionPreference = 'Stop'

	# The language, as Fipni itself finds it (internal/i18n/i18n.go).
	$spanish = "$(@($env:FIPNI_LANG, $env:LC_ALL, $env:LC_MESSAGES, $env:LANG) | Where-Object { $_ } | Select-Object -First 1)" -match '^es([._-]|$)'

	# Text gives one of two texts, with the values filled into {0}, {1}...
	function Text($english, $other, $values) {
		$text = $english
		if ($spanish) { $text = [Net.WebUtility]::HtmlDecode($other) }
		$text -f @($values)
	}
	function Fail($english, $other, $values) { throw (Text $english $other $values) }
	# Not Invoke-WebRequest: in 5.1 it takes a folder's name with [ ] in it for a pattern, and its
	# bar makes it many times slower. GitHub leads to where the files are. That is followed here, one
	# step after another, as 5.1 would also go on to an address without encryption by itself.
	function Get-File($address, $file) {
		$at = $first = [Uri]$address
		$reply = $null
		try {
			for ($step = 1; ; $step++) {
				if ($at.Scheme -ne $first.Scheme) { Fail 'it leads to another kind of address: {0}' 'lleva a otro tipo de direcci&oacute;n: {0}' $at }
				if ($step -gt 10) { Fail 'it leads on and on' 'lleva de una direcci&oacute;n a otra sin fin' }
				$ask = [Net.WebRequest]::Create($at)
				$ask.AllowAutoRedirect = $false
				try { $reply = $ask.GetResponse() }
				catch {
					# PowerShell 6 calls it an error to be led on, and has the reply in that.
					$reply = $_.Exception.GetBaseException().Response
					if (-not $reply -or [int]$reply.StatusCode -notin 300..399) { throw }
				}
				if ([int]$reply.StatusCode -lt 300) { break }
				$at = New-Object Uri $at, ([string]$reply.Headers['Location'])
				$reply.Close()
			}
			$out = [IO.File]::Create($file)
			try { $reply.GetResponseStream().CopyTo($out) } finally { $out.Dispose() }
		}
		catch { Fail 'The download did not work: {0} ({1})' 'La descarga no ha funcionado: {0} ({1})' $address, $_.Exception.GetBaseException().Message }
		finally { if ($reply) { $reply.Close() } }
	}

	# Where the releases are. FIPNI_DOWNLOADS is for trying a release that is not published yet,
	# from this computer itself and from nowhere else. It is said loudly, as the checksums come from
	# the same place, so they say nothing about where that is.
	$from = 'https://github.com/fipni-app/fipni/releases'
	if ($env:FIPNI_DOWNLOADS) {
		$from = $env:FIPNI_DOWNLOADS
		if ($from -notmatch '\Ahttp://127\.0\.0\.1:[0-9]+(/|\z)') {
			Fail 'FIPNI_DOWNLOADS is only for trying a release from this computer itself, like http://127.0.0.1:8000. To get Fipni from GitHub, take it away: $env:FIPNI_DOWNLOADS = ""' `
				'FIPNI_DOWNLOADS es solo para probar una versi&oacute;n desde este mismo ordenador, como http://127.0.0.1:8000. Para descargar Fipni de GitHub, qu&iacute;talo: $env:FIPNI_DOWNLOADS = ""'
		}
	}
	# NotGitHub warns when this is no release from GitHub, first and last.
	function NotGitHub {
		if ($env:FIPNI_DOWNLOADS) {
			Write-Host (Text @'

ATTENTION: this does NOT come from GitHub, but from {0}
as FIPNI_DOWNLOADS is set. If that was not you, stop here and install nothing.

'@ @'

ATENCI&Oacute;N: esto NO viene de GitHub, sino de {0}
porque FIPNI_DOWNLOADS tiene un valor. Si no has sido t&uacute;, para aqu&iacute; y no instales nada.

'@ $from)
		}
	}
	NotGitHub
	$version = $env:FIPNI_VERSION
	$list = "$from/latest/download/SHA256SUMS"
	if ($version) {
		if ($version -cnotmatch '\Av[0-9][0-9a-z.-]*\z') { Fail 'FIPNI_VERSION must be like v0.1.0.' 'FIPNI_VERSION debe ser como v0.1.0.' }
		$list = "$from/download/$version/SHA256SUMS"
	}

	# Which kind of computer this is. A 32-bit window has the real answer in the first one.
	if ($env:OS -ne 'Windows_NT') {
		Fail 'This script is for Windows. For Linux and Macs there is another one: {0}' 'Este script es para Windows. Para Linux y Mac hay otro: {0}' "$from/latest/download/install.sh"
	}
	$processor = $env:PROCESSOR_ARCHITEW6432
	if (-not $processor) { $processor = $env:PROCESSOR_ARCHITECTURE }
	if ($processor -ne 'AMD64') {
		Fail 'There is no ready-made Fipni for this processor ({0}). It can be built from its source: https://github.com/fipni-app/fipni/blob/main/docs/install.md' `
			'No hay un Fipni ya hecho para este procesador ({0}). Se puede compilar desde su c&oacute;digo fuente: https://github.com/fipni-app/fipni/blob/main/docs/es/install.md' $processor
	}

	# An administrator's window opens in Windows' own folder, where nothing of ours belongs.
	$here = (Get-Location -PSProvider FileSystem).ProviderPath
	if ($env:SystemRoot -and "$here\".StartsWith("$env:SystemRoot\", [StringComparison]::OrdinalIgnoreCase)) {
		Fail 'This is a folder of Windows itself ({0}). Go to your own first: cd ~' 'Esta es una carpeta del propio Windows ({0}). Ve antes a la tuya: cd ~' $here
	}

	# A folder for the work, here, so that the last step is only a new name. It is deleted
	# however this ends.
	$work = Join-Path $here ('.fipni-download-' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
	try { $null = New-Item -ItemType Directory -Path $work }
	catch { Fail 'Cannot make a folder here ({0}). Go to a folder of your own first: cd ~' 'No se puede crear una carpeta aqu&iacute; ({0}). Ve antes a una carpeta tuya: cd ~' $here }
	try {
		# The list says which version it is for, and which checksum the archive must have.
		$sums = Join-Path $work 'SHA256SUMS'
		Get-File $list $sums
		$lines = @([IO.File]::ReadAllLines($sums) -cmatch '\A[0-9a-f]{64}  fipni-v[0-9][0-9a-z.-]*-windows-amd64\.zip\z')
		if ($lines.Count -ne 1) {
			Fail 'The list of checksums has no single line for this computer (windows-amd64), so nothing can be checked: {0}' `
				'La lista de sumas de comprobaci&oacute;n no tiene una &uacute;nica l&iacute;nea para este ordenador (windows-amd64), as&iacute; que no se puede comprobar nada: {0}' $list
		}
		$wanted, $archive = $lines[0] -split '  '
		$found = $archive -replace '^fipni-' -replace '-windows-amd64\.zip$'
		if ($version -and $version -cne $found) {
			Fail 'The list of checksums is for {0}, not for {1}: {2}' 'La lista de sumas de comprobaci&oacute;n es de {0}, no de {1}: {2}' $found, $version, $list
		}
		$version = $found
		$name = "fipni-$version"
		$folder = Join-Path $here $name
		if (Test-Path -LiteralPath $folder) {
			Fail '{0} is here already ({1}). Delete it or give it another name, or go to another folder.' `
				'{0} ya est&aacute; aqu&iacute; ({1}). B&oacute;rralo o c&aacute;mbiale el nombre, o ve a otra carpeta.' $name, $here
		}

		Write-Host (Text 'Downloading Fipni {0} (windows-amd64)...' 'Descargando Fipni {0} (windows-amd64)...' $version)
		$zip = Join-Path $work 'archive.zip'
		Get-File "$from/download/$version/$archive" $zip
		# Not Get-FileHash: a 5.1 that was started from a PowerShell 7 may not find it.
		$stream = [IO.File]::OpenRead($zip)
		$sha = [Security.Cryptography.SHA256]::Create()
		try { $sum = [BitConverter]::ToString($sha.ComputeHash($stream)) -replace '-' }
		finally { $stream.Dispose(); $sha.Dispose() }
		if ($sum -ne $wanted) {
			Fail 'THE CHECKSUM IS WRONG. The download is damaged, or it is not the file that belongs there. It was deleted, and nothing was unpacked. Try again; if it stays so, tell us: https://github.com/fipni-app/fipni/issues' `
				'LA SUMA DE COMPROBACI&Oacute;N NO COINCIDE. La descarga est&aacute; da&ntilde;ada, o no es el archivo que deber&iacute;a ser. Se ha borrado, y no se ha desempaquetado nada. Int&eacute;ntalo otra vez; si sigue igual, av&iacute;sanos: https://github.com/fipni-app/fipni/issues'
		}

		Add-Type -AssemblyName System.IO.Compression.FileSystem
		[IO.Compression.ZipFile]::ExtractToDirectory($zip, $work)
		# It must start here, too. Fipni says its version and does nothing else.
		$says = ''
		try { $says = "$(& (Join-Path (Join-Path $work $name) 'fipni.exe') version)"; if ($LASTEXITCODE -ne 0) { $says = '' } } catch { }
		if (-not $says.EndsWith(" $version")) {
			Fail 'The download is right, but this Fipni does not start on this computer. Nothing was kept. Windows may have blocked it, as it is not signed: see the guide, https://github.com/fipni-app/fipni/blob/main/docs/install.md' `
				'La descarga es correcta, pero este Fipni no arranca en este ordenador. No se ha guardado nada. Puede que Windows lo haya bloqueado, porque no est&aacute; firmado: mira la gu&iacute;a, https://github.com/fipni-app/fipni/blob/main/docs/es/install.md'
		}
		# A virus scanner can hold a new program for a moment, and Windows then refuses the new name.
		for ($try = 1; ; $try++) {
			try { [IO.Directory]::Move((Join-Path $work $name), $folder); break }
			catch { if ($try -ge 20) { throw }; Start-Sleep -Milliseconds 500 }
		}
	} finally {
		for ($try = 1; $try -le 20 -and (Test-Path -LiteralPath $work); $try++) {
			if ($try -gt 1) { Start-Sleep -Milliseconds 500 }
			Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
		}
	}

	# In quotes, for whoever types it. PowerShell takes five signs for the end of them, the four curly
	# apostrophes too, and each is written twice.
	$typed = $folder -replace "(['\u2018-\u201b])", '$1$1'
	Write-Host (Text @'
The checksum is right. Fipni {0} is in {1}. Nothing is installed yet.

To install it, or to upgrade the one that is installed (make a backup first), open a PowerShell window
as the administrator (right-click Start, then "Terminal (Admin)" or "Windows PowerShell (Admin)") and type:

  cd -LiteralPath '{2}'
  .\fipni.exe service install

That gives Fipni a user of its own, so that agents cannot approve their own changes. The guide, also for
a simpler way without the administrator: {1}\docs\own-user.md
There is an icon for the taskbar too, fipni-tray.exe, in the same folder. Its guide: {1}\docs\tray.md
'@ @'
La suma de comprobaci&oacute;n coincide. Fipni {0} est&aacute; en {1}. Todav&iacute;a no hay nada instalado.

Para instalarlo, o para actualizar el que ya est&aacute; instalado (haz antes una copia de seguridad), abre una
ventana de PowerShell como administrador (clic derecho en Inicio, y "Terminal (Administrador)" o
"Windows PowerShell (Administrador)") y escribe:

  cd -LiteralPath '{2}'
  .\fipni.exe service install

Eso le da a Fipni un usuario propio, para que los agentes no puedan aprobar sus propios cambios. La gu&iacute;a,
tambi&eacute;n para una manera m&aacute;s sencilla, sin administrador: {1}\docs\es\own-user.md
Tambi&eacute;n hay un icono para la barra de tareas, fipni-tray.exe, en la misma carpeta. Su gu&iacute;a: {1}\docs\es\tray.md
'@ $version, $folder, $typed)
	NotGitHub
}

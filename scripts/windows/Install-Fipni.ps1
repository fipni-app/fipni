# Fipni Windows Graphical Installer (double-click via Install-Fipni.cmd)
# Zero external dependencies: uses built-in Windows PowerShell 5.1 + WPF.
# Pure ASCII source with HTML-decoded Spanish strings so PowerShell 5.1 never
# mangles accents regardless of system codepage.

param(
    [switch]$SelfCheck
)

$ErrorActionPreference = 'Stop'

# Detect language (FIPNI_LANG > LANG > Windows UI culture)
$langHint = @($env:FIPNI_LANG, $env:LC_ALL, $env:LC_MESSAGES, $env:LANG) | Where-Object { $_ } | Select-Object -First 1
if (-not $langHint) {
    $langHint = [Globalization.CultureInfo]::CurrentUICulture.Name
}
$isSpanish = "$langHint" -match '^es([._-]|$)'

function T([string]$en, [string]$es) {
    if ($isSpanish) { return [Net.WebUtility]::HtmlDecode($es) }
    return $en
}

# Locate fipni.exe and fipni-tray.exe next to this script, or in the repo root (two levels up).
$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$searchDirs = @(
    $scriptDir,
    (Split-Path -Parent (Split-Path -Parent $scriptDir))
)
$fipniExe = $null
$trayExe = $null
$iconFile = $null
foreach ($d in $searchDirs) {
    $cand = Join-Path $d 'fipni.exe'
    if (-not $fipniExe -and (Test-Path -LiteralPath $cand)) {
        $fipniExe = $cand
        $tCand = Join-Path $d 'fipni-tray.exe'
        if (Test-Path -LiteralPath $tCand) { $trayExe = $tCand }
        $iCand = Join-Path $d 'logo\on.ico'
        if (Test-Path -LiteralPath $iCand) { $iconFile = $iCand }
        elseif (Test-Path -LiteralPath (Join-Path $d 'on.ico')) { $iconFile = Join-Path $d 'on.ico' }
    }
}

if ($SelfCheck) {
    Write-Output "FIPNI_INSTALLER_SYNTAX_OK lang=$(if($isSpanish){'es'}else{'en'}) foundFipni=$([bool]$fipniExe) foundTray=$([bool]$trayExe)"
    exit 0
}

Add-Type -AssemblyName PresentationFramework, PresentationCore, WindowsBase

function New-Shortcut([string]$lnkPath, [string]$target, [string]$args, [string]$icon, [string]$desc) {
    $shell = New-Object -ComObject WScript.Shell
    $sc = $shell.CreateShortcut($lnkPath)
    $sc.TargetPath = $target
    if ($args) { $sc.Arguments = $args }
    if ($icon -and (Test-Path -LiteralPath $icon)) { $sc.IconLocation = $icon }
    if ($desc) { $sc.Description = $desc }
    $sc.WorkingDirectory = Split-Path -Parent $target
    $sc.Save()
}

function Stop-RunningTray {
    Get-Process -Name 'fipni-tray' -ErrorAction SilentlyContinue | ForEach-Object {
        try {
            $_.CloseMainWindow() | Out-Null
            if (-not $_.WaitForExit(2000)) {
                $_.Kill()
                $_.WaitForExit(2000) | Out-Null
            }
        } catch { }
    }
}

# PowerShell single-quoted string escaping: straight apostrophe plus the four curly
# ones (U+2018..U+201B) that PowerShell treats as quote terminators.
function Quote-PS([string]$s) {
    return $s -replace "(['\u2018-\u201b])", '$1$1'
}

# Run a command and capture its real stdout/stderr + exit code (elevated or normal)
# so service install steps and errors are never hidden from the user.
# Non-elevated commands (such as "fipni web", whose output may hold a one-time setup
# link) stay strictly in memory and never write anything to disk.
function Invoke-Captured([string]$exe, [string]$argLine, [bool]$elevated) {
    if (-not $elevated) {
        $psi = New-Object Diagnostics.ProcessStartInfo
        $psi.FileName = $exe
        $psi.Arguments = $argLine
        $psi.RedirectStandardOutput = $true
        $psi.RedirectStandardError = $true
        $psi.UseShellExecute = $false
        $psi.CreateNoWindow = $true
        $p = [Diagnostics.Process]::Start($psi)
        $out = $p.StandardOutput.ReadToEnd()
        $err = $p.StandardError.ReadToEnd()
        $p.WaitForExit()
        return @{ Code = $p.ExitCode; Output = ($out + "`n" + $err).Trim() }
    }

    $logFile = Join-Path $env:TEMP ('fipni-install-' + [Guid]::NewGuid().ToString('N').Substring(0, 8) + '.log')
    try {
        $psExe = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
        $qExe = Quote-PS $exe
        $qLog = Quote-PS $logFile
        $cmd = "& '$qExe' $argLine *> '$qLog'; exit `$LASTEXITCODE"
        $enc = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($cmd))
        $p = Start-Process -FilePath $psExe -ArgumentList "-NoProfile -ExecutionPolicy Bypass -EncodedCommand $enc" -Verb RunAs -PassThru -Wait -WindowStyle Hidden
        $output = if (Test-Path -LiteralPath $logFile) { ([IO.File]::ReadAllText($logFile)).Trim() } else { '' }
        return @{ Code = $p.ExitCode; Output = $output }
    } finally {
        Remove-Item -LiteralPath $logFile -Force -ErrorAction SilentlyContinue
    }
}

$titleText      = T 'Install Fipni' 'Instalar Fipni'
$subtitleText   = T 'Self-hosted shared memory, wiki, and safety layer for AI agents.' 'Memoria compartida, wiki y capa de seguridad local para tus agentes de IA.'
$modeHeader     = T 'Choose how Fipni should run on this PC' 'Elige c&oacute;mo instalar Fipni en este PC'
$optOwnTitle    = T 'Recommended: Isolated Fipni user (Admin)' 'Recomendado: Usuario aislado de Fipni (Administrador)'
$optOwnDesc     = T 'Installs into C:\Program Files\Fipni as a Windows service under its own user so AI agents cannot approve their own changes.' 'Instala en C:\Program Files\Fipni como servicio bajo su propio usuario para que los agentes no puedan aprobarse cambios solos.'
$optMeTitle     = T 'Simple mode: Just for my user (No Admin)' 'Modo sencillo: Solo para mi usuario (Sin administrador)'
$optMeDesc      = T 'Installs into your user folder and starts when you log in. Can open the one-time web setup page automatically.' 'Instala en tu carpeta de usuario y arranca al iniciar sesi&oacute;n. Puede abrir el enlace de configuraci&oacute;n web autom&aacute;ticamente.'
$chkShortcutTxt = T 'Create Start Menu shortcut (Fipni)' 'Crear acceso directo en el Men&uacute; Inicio (Fipni)'
$chkOpenTxt     = T 'Launch Fipni icon after installing (and open one-time setup link in Simple mode)' 'Iniciar el icono de Fipni al terminar (y abrir el enlace inicial en modo sencillo)'
$btnInstallTxt   = T 'Install Fipni' 'Instalar Fipni'
$btnUninstallTxt = T 'Uninstall' 'Desinstalar'
$btnCancelTxt    = T 'Close' 'Cerrar'
$readyStatus    = T 'Ready to install. Service output and next steps will appear below.' 'Listo para instalar. Los pasos del servicio y posibles errores aparecer&aacute;n abajo.'

[xml]$xaml = @"
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation"
        xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml"
        Title="$titleText" Width="560" SizeToContent="Height" ResizeMode="NoResize"
        WindowStartupLocation="CenterScreen" Background="#F7F7F8" FontFamily="Segoe UI">
  <Border Margin="18" Background="#FFFFFF" CornerRadius="14" BorderBrush="#E6E7EB" BorderThickness="1" Padding="24">
    <StackPanel>
      <StackPanel Orientation="Horizontal" VerticalAlignment="Center" Margin="0,0,0,6">
        <Border Width="34" Height="34" CornerRadius="8" Background="#FDF0EC" BorderBrush="#F3C9BC" BorderThickness="1" Margin="0,0,12,0">
          <TextBlock Text="F" Foreground="#D95732" FontSize="18" FontWeight="Bold" HorizontalAlignment="Center" VerticalAlignment="Center"/>
        </Border>
        <StackPanel>
          <TextBlock Text="$titleText" FontSize="20" FontWeight="Bold" Foreground="#15171C"/>
          <TextBlock Text="$subtitleText" FontSize="12" Foreground="#6C7280" TextWrapping="Wrap" Margin="0,2,0,0"/>
        </StackPanel>
      </StackPanel>

      <Separator Margin="0,14,0,14" Background="#E6E7EB"/>

      <TextBlock Text="$modeHeader" FontSize="13" FontWeight="SemiBold" Foreground="#15171C" Margin="0,0,0,10"/>

      <Border Background="#FAFAFA" BorderBrush="#E6E7EB" BorderThickness="1" CornerRadius="10" Padding="12" Margin="0,0,0,8">
        <RadioButton x:Name="RbOwn" IsChecked="True" GroupName="Mode">
          <StackPanel Margin="4,-2,0,0">
            <TextBlock Text="$optOwnTitle" FontWeight="SemiBold" FontSize="13" Foreground="#15171C"/>
            <TextBlock Text="$optOwnDesc" FontSize="11.5" Foreground="#4B505C" TextWrapping="Wrap" Margin="0,3,0,0"/>
          </StackPanel>
        </RadioButton>
      </Border>

      <Border Background="#FAFAFA" BorderBrush="#E6E7EB" BorderThickness="1" CornerRadius="10" Padding="12" Margin="0,0,0,14">
        <RadioButton x:Name="RbMe" GroupName="Mode">
          <StackPanel Margin="4,-2,0,0">
            <TextBlock Text="$optMeTitle" FontWeight="SemiBold" FontSize="13" Foreground="#15171C"/>
            <TextBlock Text="$optMeDesc" FontSize="11.5" Foreground="#4B505C" TextWrapping="Wrap" Margin="0,3,0,0"/>
          </StackPanel>
        </RadioButton>
      </Border>

      <CheckBox x:Name="ChkShortcut" IsChecked="True" Content="$chkShortcutTxt" FontSize="12.5" Foreground="#15171C" Margin="2,0,0,6"/>
      <CheckBox x:Name="ChkOpen" IsChecked="True" Content="$chkOpenTxt" FontSize="12.5" Foreground="#15171C" Margin="2,0,0,14"/>

      <Border x:Name="StatusBox" Background="#F3F7FD" BorderBrush="#CFE0F9" BorderThickness="1" CornerRadius="8" Padding="10,8" Margin="0,0,0,10">
        <TextBlock x:Name="StatusText" Text="$readyStatus" FontSize="12" Foreground="#1E4B8F" TextWrapping="Wrap"/>
      </Border>

      <TextBox x:Name="LogBox" Visibility="Collapsed" IsReadOnly="True" TextWrapping="Wrap"
               VerticalScrollBarVisibility="Auto" MaxHeight="130" FontFamily="Consolas" FontSize="11"
               Background="#FAFAFA" BorderBrush="#E6E7EB" Padding="8" Margin="0,0,0,14"/>

      <StackPanel Orientation="Horizontal" HorizontalAlignment="Right">
        <Button x:Name="BtnUninstall" Content="$btnUninstallTxt" Padding="14,8" Margin="0,0,8,0"
                Background="#FEF0EF" Foreground="#A62626" BorderBrush="#F7C4C0" BorderThickness="1" FontSize="13" Cursor="Hand"/>
        <Button x:Name="BtnCancel" Content="$btnCancelTxt" Padding="16,8" Margin="0,0,8,0"
                Background="#FFFFFF" Foreground="#15171C" BorderBrush="#D6D9E0" BorderThickness="1" FontSize="13" Cursor="Hand"/>
        <Button x:Name="BtnInstall" Content="$btnInstallTxt" Padding="18,8"
                Background="#D95732" Foreground="#FFFFFF" BorderBrush="#D95732" BorderThickness="1" FontSize="13" FontWeight="SemiBold" Cursor="Hand"/>
      </StackPanel>
    </StackPanel>
  </Border>
</Window>
"@

$reader = New-Object System.Xml.XmlNodeReader $xaml
$window = [Windows.Markup.XamlReader]::Load($reader)

$rbOwn       = $window.FindName('RbOwn')
$chkShortcut = $window.FindName('ChkShortcut')
$chkOpen     = $window.FindName('ChkOpen')
$statusBox   = $window.FindName('StatusBox')
$statusText  = $window.FindName('StatusText')
$logBox      = $window.FindName('LogBox')
$btnInstall   = $window.FindName('BtnInstall')
$btnUninstall = $window.FindName('BtnUninstall')
$btnCancel    = $window.FindName('BtnCancel')

function Set-Status([string]$msg, [string]$kind) {
    $statusText.Text = $msg
    switch ($kind) {
        'good' {
            $statusBox.Background = '#EDF8F1'
            $statusBox.BorderBrush = '#BDE4CB'
            $statusText.Foreground = '#166534'
        }
        'bad' {
            $statusBox.Background = '#FEF0EF'
            $statusBox.BorderBrush = '#F7C4C0'
            $statusText.Foreground = '#A62626'
        }
        default {
            $statusBox.Background = '#F3F7FD'
            $statusBox.BorderBrush = '#CFE0F9'
            $statusText.Foreground = '#1E4B8F'
        }
    }
    [Windows.Threading.Dispatcher]::CurrentDispatcher.Invoke([Action]{}, [Windows.Threading.DispatcherPriority]::Background)
}

function Show-Log([string]$text) {
    if ($text) {
        $logBox.Text = $text
        $logBox.Visibility = 'Visible'
    }
}

if (-not $fipniExe) {
    Set-Status (T 'Could not find fipni.exe next to this installer. Extract the full Fipni ZIP first.' 'No se encontr&oacute; fipni.exe junto a este instalador. Extrae primero el ZIP completo de Fipni.') 'bad'
    $btnInstall.IsEnabled = $false
}

$btnCancel.Add_Click({ $window.Close() })

$btnUninstall.Add_Click({
    $btnInstall.IsEnabled = $false
    $btnUninstall.IsEnabled = $false
    $btnCancel.IsEnabled = $false
    try {
        $ownMode = [bool]$rbOwn.IsChecked
        Set-Status (T 'Closing Fipni tray icon and removing service, shortcuts, and autostart entries...' 'Cerrando el icono de Fipni y eliminando servicio, accesos directos e inicio autom&aacute;tico...') 'info'
        Stop-RunningTray

        # Remove autostart registry entries cleanly.
        foreach ($rk in @('HKCU:\Software\Microsoft\Windows\CurrentVersion\Run', 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run')) {
            if (Test-Path -LiteralPath $rk) {
                Remove-ItemProperty -LiteralPath $rk -Name 'Fipni' -ErrorAction SilentlyContinue
            }
        }

        # Remove user tray copy, icon, Start Menu shortcut, and empty folder.
        $userDir = Join-Path $env:LOCALAPPDATA 'Programs\Fipni'
        foreach ($f in @((Join-Path $userDir 'fipni-tray.exe'), (Join-Path $userDir 'fipni.ico'), (Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\Fipni.lnk'))) {
            Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue
        }

        $argLine = if ($ownMode) { 'service uninstall' } else { 'service uninstall --just-me' }
        $installedExe = if ($ownMode) { Join-Path $env:ProgramFiles 'Fipni\fipni.exe' } else { Join-Path $userDir 'fipni.exe' }
        $uninstExe = if (Test-Path -LiteralPath $installedExe) { $installedExe } else { $fipniExe }
        if ($uninstExe) {
            $res = Invoke-Captured $uninstExe $argLine $ownMode
            Show-Log $res.Output
            if ($res.Code -ne 0) {
                throw (T "fipni $argLine failed (exit code $($res.Code)). See details below." "fipni $argLine fall&oacute; (c&oacute;digo $($res.Code)). Revisa los detalles abajo.")
            }
        }

        if ((Test-Path -LiteralPath $userDir) -and (@(Get-ChildItem -LiteralPath $userDir -Force -ErrorAction SilentlyContinue).Count -eq 0)) {
            Remove-Item -LiteralPath $userDir -Force -ErrorAction SilentlyContinue
        }

        Set-Status (T 'Fipni program, tray icon, shortcuts, and startup entries were removed cleanly. Your wiki data folder was kept unless you delete it manually.' 'El programa Fipni, su icono, accesos directos e inicio autom&aacute;tico se eliminaron por completo. Tu carpeta de datos/wiki se conserv&oacute; por seguridad.') 'good'
    } catch {
        Set-Status ($_.Exception.Message) 'bad'
    } finally {
        $btnInstall.IsEnabled = [bool]$fipniExe
        $btnUninstall.IsEnabled = $true
        $btnCancel.IsEnabled = $true
    }
})

$btnInstall.Add_Click({
    $btnInstall.IsEnabled = $false
    $btnCancel.IsEnabled = $false
    try {
        $ownMode = [bool]$rbOwn.IsChecked
        Set-Status (T 'Closing any running Fipni tray icon and installing service...' 'Cerrando el icono de Fipni si estaba abierto e instalando el servicio...') 'info'
        Stop-RunningTray

        $argLine = if ($ownMode) { 'service install' } else { 'service install --just-me' }
        $res = Invoke-Captured $fipniExe $argLine $ownMode
        Show-Log $res.Output
        if ($res.Code -ne 0) {
            throw (T "fipni $argLine failed (exit code $($res.Code)). See details below." "fipni $argLine fall&oacute; (c&oacute;digo $($res.Code)). Revisa los detalles abajo.")
        }

        # Install fipni-tray.exe into %LOCALAPPDATA%\Programs\Fipni so shortcuts always have a stable path.
        $userDir = Join-Path $env:LOCALAPPDATA 'Programs\Fipni'
        $null = New-Item -ItemType Directory -Path $userDir -Force
        $installedTray = Join-Path $userDir 'fipni-tray.exe'
        if ($trayExe -and (Test-Path -LiteralPath $trayExe)) {
            Copy-Item -LiteralPath $trayExe -Destination $installedTray -Force
        }
        $installedIcon = Join-Path $userDir 'fipni.ico'
        if ($iconFile -and (Test-Path -LiteralPath $iconFile)) {
            Copy-Item -LiteralPath $iconFile -Destination $installedIcon -Force
        }

        if ($chkShortcut.IsChecked -and (Test-Path -LiteralPath $installedTray)) {
            $startMenu = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
            $lnk = Join-Path $startMenu 'Fipni.lnk'
            New-Shortcut $lnk $installedTray '--open' $installedIcon (T 'Open Fipni shared AI wiki' 'Abrir el wiki compartido Fipni')
        }

        # In Simple mode (--just-me), we can ask fipni web for the one-time /web/setup link directly.
        $setupUrl = $null
        if (-not $ownMode) {
            $userFipni = Join-Path $userDir 'fipni.exe'
            $webExe = if (Test-Path -LiteralPath $userFipni) { $userFipni } else { $fipniExe }
            $webRes = Invoke-Captured $webExe 'web' $false
            if ($webRes.Code -eq 0) {
                $mSetup = [regex]::Match($webRes.Output, 'http://127\.0\.0\.1:[0-9]+/web/setup\?code=fipni_login_[A-Za-z0-9_-]+')
                $mLogin = [regex]::Match($webRes.Output, 'http://127\.0\.0\.1:[0-9]+/web/login\?code=fipni_login_[A-Za-z0-9_-]+')
                if ($mSetup.Success) { $setupUrl = $mSetup.Value }
                elseif ($mLogin.Success) { $setupUrl = $mLogin.Value }
            }
        }

        if ($ownMode) {
            Set-Status (T 'Fipni is installed! See the output below for the command to set your web password or open your first setup link.' 'Fipni est&aacute; instalado! Revisa la salida de abajo para el comando que crea tu contrase&ntilde;a web o tu primer enlace de configuraci&oacute;n.') 'good'
        } else {
            Set-Status (T 'Fipni is installed and running!' 'Fipni qued&oacute; instalado y en marcha!') 'good'
        }

        if ($chkOpen.IsChecked) {
            if (Test-Path -LiteralPath $installedTray) {
                Start-Process -FilePath $installedTray
            }
            if ($setupUrl) {
                Start-Process $setupUrl
            }
        }
    } catch {
        Set-Status ($_.Exception.Message) 'bad'
        $btnInstall.IsEnabled = $true
    } finally {
        $btnCancel.IsEnabled = $true
    }
})

$null = $window.ShowDialog()

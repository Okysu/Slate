; Git Slate Desktop Windows Installer (NSIS)
; Per-user installation (zero UAC admin prompt), EnVar user-level PATH management.
; Bundles:
;   - git-slate-desktop.exe (GUI subsystem, NEVER added to PATH)
;   - bin\git-slate.exe     (Console CLI, optionally added to HKCU PATH via EnVar)
;   - mingit\               (Private portable MinGit, NEVER added to system PATH)
;   - git-slate.zh-CN.html & git-slate.en.html

Unicode True
RequestExecutionLevel user

!include "MUI2.nsh"

!define APP_NAME "Git Slate"
!define APP_EXE "git-slate-desktop.exe"
!ifndef VERSION
  !define VERSION "0.1.0"
!endif

Name "${APP_NAME} ${VERSION}"
OutFile "git-slate-desktop-${VERSION}-windows-amd64-setup.exe"
InstallDir "$LOCALAPPDATA\Programs\Git Slate"
InstallDirRegKey HKCU "Software\GitSlate" "InstallDir"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "SimpChinese"
!insertmacro MUI_LANGUAGE "English"

Section "Git Slate Desktop (Required)" SecCore
  SectionIn RO
  SetOutPath "$INSTDIR"
  File "..\..\..\bin\git-slate-desktop.exe"
  File "..\..\man\git-slate.zh-CN.html"
  File "..\..\man\git-slate.en.html"

  ; Private portable MinGit (placed in $INSTDIR\mingit, never exposed to PATH)
  SetOutPath "$INSTDIR\mingit"
  ; File /r "..\..\..\third_party\mingit\*.*"

  ; Standalone console CLI binary
  SetOutPath "$INSTDIR\bin"
  File "..\..\..\bin\git-slate.exe"

  ; Check WebView2 Evergreen Runtime (read-only registry check; never silently trigger UAC)
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${If} $0 == ""
    ReadRegStr $0 HKCU "SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
  ${EndIf}
  ${If} $0 == ""
    MessageBox MB_ICONINFORMATION "WebView2 Runtime was not detected. Please install Microsoft Edge WebView2 Runtime (or the intranet offline installer) before launching Git Slate."
  ${EndIf}

  WriteRegStr HKCU "Software\GitSlate" "InstallDir" "$INSTDIR"
  WriteUninstaller "$INSTDIR\Uninstall.exe"

  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortcut "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}"
SectionEnd

Section "Install CLI (git slate) to User PATH" SecCLI
  ; Use EnVar plugin to add ONLY $INSTDIR\bin to HKCU PATH (never $INSTDIR root).
  EnVar::SetHKCU
  EnVar::AddValue "PATH" "$INSTDIR\bin"
  Pop $0
  WriteRegStr HKCU "Software\GitSlate" "AddedToPath" "1"
SectionEnd

Section "Uninstall"
  ; Remove ONLY the bin entry added by this installer from HKCU PATH and broadcast WM_SETTINGCHANGE.
  ReadRegStr $1 HKCU "Software\GitSlate" "AddedToPath"
  ${If} $1 == "1"
    EnVar::SetHKCU
    EnVar::DeleteValue "PATH" "$INSTDIR\bin"
    Pop $0
  ${EndIf}

  Delete "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"
  RMDir /r "$INSTDIR\bin"
  RMDir /r "$INSTDIR\mingit"
  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\git-slate.zh-CN.html"
  Delete "$INSTDIR\git-slate.en.html"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "Software\GitSlate"
SectionEnd

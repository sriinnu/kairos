; Kairos-Setup.exe: for the current user, without administrator rights.
; build.sh runs this with VERSION, FROM (kairos.exe, extension, LICENSE) and OUT.
Unicode true
!include MUI2.nsh
!include WinVer.nsh
!include FileFunc.nsh

!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Kairos"

Name "Kairos"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\Kairos"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ManifestDPIAware true
BrandingText "Kairos ${VERSION}"

VIProductVersion "${VERSION}.0"
VIAddVersionKey ProductName "Kairos"
VIAddVersionKey ProductVersion "${VERSION}"
VIAddVersionKey FileVersion "${VERSION}"
VIAddVersionKey FileDescription "Kairos Setup"
VIAddVersionKey CompanyName "Sriinnu"
VIAddVersionKey LegalCopyright "MIT License"

!define MUI_ICON "${FROM}\kairos.ico"
!define MUI_UNICON "${FROM}\kairos.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "${FROM}\side.bmp"
!define MUI_WELCOMEPAGE_TITLE "Install Kairos ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "Kairos keeps your work hours on this computer.$\r$\n$\r$\nIf you have Kairos already, this updates it. Your hours stay where they are.$\r$\n$\r$\nYou need Chrome or Edge."
!define MUI_FINISHPAGE_TITLE "Kairos is installed"
!define MUI_FINISHPAGE_TEXT "The browser opens next. The first time, it shows how to add Kairos there."
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open Kairos in the browser"
!define MUI_FINISHPAGE_RUN_FUNCTION OpenKairos
!define MUI_UNCONFIRMPAGE_TEXT_TOP "This removes the Kairos program. Your hours stay on this computer."

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Function .onInit
  ${IfNot} ${AtLeastWin10}
    MessageBox MB_OK|MB_ICONSTOP "Kairos needs Windows 10 or later." /SD IDOK
    Abort
  ${EndIf}
FunctionEnd

Function OpenKairos
  nsExec::Exec '"$INSTDIR\kairos.exe" open'
FunctionEnd

Section
  SetOutPath "$INSTDIR"
  ; The browser may be running the old program. Windows lets it be renamed then,
  ; but not overwritten.
  Delete "$INSTDIR\kairos.old.exe"
  ClearErrors
  Rename "$INSTDIR\kairos.exe" "$INSTDIR\kairos.old.exe"
  ClearErrors
  File "${FROM}\kairos.exe"
  ${If} ${Errors}
    Rename "$INSTDIR\kairos.old.exe" "$INSTDIR\kairos.exe"
    Abort "Kairos is in use. Close the browser and run this again. Nothing was changed."
  ${EndIf}
  Delete "$INSTDIR\kairos.old.exe"
  File "${FROM}\installed.txt"
  File "${FROM}\LICENSE.txt"
  File "${FROM}\kairos.ico"
  RMDir /r "$INSTDIR\extension"
  File /r "${FROM}\extension"

  nsExec::ExecToStack '"$INSTDIR\kairos.exe" browser install'
  Pop $0
  Pop $1
  DetailPrint "$1"
  ${If} $0 != 0
    MessageBox MB_OK|MB_ICONSTOP "Kairos could not connect to the browser:$\r$\n$\r$\n$1" /SD IDOK
    SetErrorLevel 2
    Abort
  ${EndIf}

  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Kairos.lnk" "$INSTDIR\kairos.exe" "open" "$INSTDIR\kairos.ico" 0 SW_SHOWMINIMIZED "" "Open Kairos in the browser"
  WriteRegStr HKCU "${KEY}" DisplayName "Kairos"
  WriteRegStr HKCU "${KEY}" DisplayVersion "${VERSION}"
  WriteRegStr HKCU "${KEY}" DisplayIcon "$INSTDIR\kairos.ico"
  WriteRegStr HKCU "${KEY}" Publisher "Sriinnu"
  WriteRegStr HKCU "${KEY}" URLInfoAbout "https://github.com/sriinnu/kairos"
  WriteRegStr HKCU "${KEY}" InstallLocation "$INSTDIR"
  WriteRegStr HKCU "${KEY}" UninstallString '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${KEY}" QuietUninstallString '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${KEY}" NoModify 1
  WriteRegDWORD HKCU "${KEY}" NoRepair 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${KEY}" EstimatedSize $0
SectionEnd

; Everything that removes something in Kairos asks twice. The page after this asks again.
Function un.onInit
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Remove the Kairos program from this computer? Your hours stay." /SD IDYES IDYES +2
  Abort
FunctionEnd

Section Uninstall
  ; Only what was installed goes. The hours are in another folder.
  nsExec::Exec '"$INSTDIR\kairos.exe" browser uninstall'
  Delete "$SMPROGRAMS\Kairos.lnk"
  Delete "$INSTDIR\kairos.exe"
  Delete "$INSTDIR\kairos.old.exe"
  Delete "$INSTDIR\installed.txt"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\kairos.ico"
  RMDir /r "$INSTDIR\extension"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "${KEY}"
SectionEnd

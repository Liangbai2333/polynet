; The installer of Polynet for Windows: the app and the background service, for
; everybody who uses the computer (docs/decisions.md ADR-044). build.sh compiles
; it with these:
;   VERSION   "v0.2.0", shown to the user
;   NUMBERS   "0.2.0.0", for the properties of the file
;   ARCH      amd64 or arm64
;   APP       the app, PolynetApp.exe
;   SERVICE   the background service, polynet.exe
;   PICTURE   the picture at the side
;   OUTPUT    the installer
Unicode true
ManifestDPIAware true
ManifestSupportedOS Win10
SetCompressor /SOLID lzma
RequestExecutionLevel admin

Name "Polynet"
OutFile "${OUTPUT}"
; The service has a folder of its own beside this one, which polynet makes.
InstallDir "$PROGRAMFILES64\Polynet App"
BrandingText "Polynet ${VERSION}"

VIProductVersion "${NUMBERS}"
VIAddVersionKey "ProductName" "Polynet"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Polynet"
VIAddVersionKey "LegalCopyright" "Polynet"

!include "MUI2.nsh"
!include "x64.nsh"
!include "WinVer.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"
!include "StrFunc.nsh"
${Using:StrFunc} StrLoc

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Polynet"
!define ICON "..\..\..\assets\icon\AppIcon.ico"
!define LICENSE "..\..\..\LICENSE"
!define THIRD_PARTY "..\..\..\licenses\windows.txt"
!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_WELCOMEFINISHPAGE_BITMAP "${PICTURE}"
!define MUI_WELCOMEFINISHPAGE_BITMAP_STRETCH AspectFitHeight
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "${PICTURE}"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP_STRETCH AspectFitHeight

!define MUI_WELCOMEPAGE_TITLE "$(WelcomeTitle)"
!define MUI_WELCOMEPAGE_TEXT "$(WelcomeText)"
!define MUI_PAGE_CUSTOMFUNCTION_SHOW NameInstallButton
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "$(FinishTitle)"
!define MUI_FINISHPAGE_TEXT "$(FinishText)"
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "$(FinishRun)"
!define MUI_FINISHPAGE_RUN_FUNCTION OpenApp
!define MUI_FINISHPAGE_NOREBOOTSUPPORT
!insertmacro MUI_PAGE_FINISH

UninstPage custom un.Ask un.Asked
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"
!insertmacro MUI_LANGUAGE "SimpChinese"
SetFont /LANG=${LANG_ENGLISH} "Segoe UI" 9
SetFont /LANG=${LANG_SIMPCHINESE} "Microsoft YaHei UI" 9

!macro Text NAME ENGLISH CHINESE
  LangString ${NAME} ${LANG_ENGLISH} "${ENGLISH}"
  LangString ${NAME} ${LANG_SIMPCHINESE} "${CHINESE}"
!macroend
!insertmacro Text WelcomeTitle "Install Polynet" "安装 Polynet"
!insertmacro Text WelcomeText "Join several Tailscale and EasyTier networks at the same time.$\r$\n$\r$\nThis installs the app and a background service. The service starts by itself and keeps your networks connected, also while the app is closed.$\r$\n$\r$\nIf Polynet is already installed, it is updated. Your networks are away for a few seconds; settings and logins stay." "同时加入多个 Tailscale 和 EasyTier 网络。$\r$\n$\r$\n将安装界面和后台服务。后台服务开机自动运行，关闭界面后网络保持连接。$\r$\n$\r$\n如果已安装 Polynet，将更新到此版本。网络会短暂断开，设置和登录均保留。"
!insertmacro Text FinishTitle "Polynet Is Installed" "Polynet 已安装"
!insertmacro Text FinishText "You find it in the Start menu, and its icon next to the clock." "可从开始菜单打开，图标显示在任务栏右侧。"
!insertmacro Text FinishRun "Open Polynet" "打开 Polynet"
!insertmacro Text NeedsWindows11 "Polynet needs Windows 11." "Polynet 需要 Windows 11。"
!insertmacro Text OtherComputer "This installer is for computers with an ARM processor. Please download the one for x64." "此安装包适用于 ARM 处理器的电脑，请下载 x64 版本。"
!insertmacro Text ServiceStep "Installing the background service" "正在安装后台服务"
!insertmacro Text AppStep "Installing the app" "正在安装界面"
!insertmacro Text ServiceFailed "The background service could not be installed, so nothing was changed.$\r$\n$\r$\n$1" "后台服务安装失败，未做任何更改。$\r$\n$\r$\n$1"
!insertmacro Text LaterVersion "A later version of Polynet is installed, so nothing was changed.$\r$\n$\r$\nTo go back to this version, uninstall Polynet first. Your networks, settings and logins are kept." "已安装更新的版本，未做任何更改。$\r$\n$\r$\n如需换回此版本，请先卸载 Polynet。网络、设置和登录均会保留。"
!insertmacro Text UninstallTitle "Uninstall Polynet" "卸载 Polynet"
!insertmacro Text UninstallText "This removes the app and the background service. All networks are disconnected." "将删除界面和后台服务，所有网络都会断开。"
!insertmacro Text UninstallData "Also delete all networks, settings and logins" "同时删除所有网络、设置和登录"
!insertmacro Text UninstallButton "Uninstall" "卸载"
!insertmacro Text UninstallService "Removing the background service" "正在删除后台服务"
!insertmacro Text UninstallFailed "The background service could not be removed, so nothing was uninstalled.$\r$\n$\r$\n$1" "后台服务删除失败，未卸载。$\r$\n$\r$\n$1"

Var Checkbox
Var DeletesData

Function .onInit
  SetRegView 64
  SetShellVarContext all
  ${IfNot} ${AtLeastBuild} 22000
    MessageBox MB_OK|MB_ICONSTOP "$(NeedsWindows11)" /SD IDOK
    SetErrorLevel 2
    Quit
  ${EndIf}
  !if "${ARCH}" == "arm64"
    ${IfNot} ${IsNativeARM64}
      MessageBox MB_OK|MB_ICONSTOP "$(OtherComputer)" /SD IDOK
      SetErrorLevel 2
      Quit
    ${EndIf}
  !endif
FunctionEnd

Function NameInstallButton
  GetDlgItem $0 $HWNDPARENT 1
  SendMessage $0 ${WM_SETTEXT} 0 "STR:$(^InstallBtn)"
FunctionEnd

; Closes the app. It has nothing to save, and the networks go on without it.
!macro CloseApp
  nsExec::Exec '"$SYSDIR\taskkill.exe" /IM PolynetApp.exe'
  Pop $0
  ${If} $0 == 0
    Sleep 1000 ; the window closes, but its icon next to the clock keeps the app
    nsExec::Exec '"$SYSDIR\taskkill.exe" /F /IM PolynetApp.exe'
    Pop $0
    Sleep 500 ; until its file can be replaced
  ${EndIf}
!macroend

Section
  SetRegView 64
  SetShellVarContext all
  SetDetailsPrint both

  ; The service first: polynet puts the version before back if the new one does
  ; not start, and then the app stays as it was too.
  DetailPrint "$(ServiceStep)"
  SetDetailsPrint listonly
  SetOutPath "$INSTDIR\service"
  File "/oname=polynet.exe" "${SERVICE}"
  nsExec::ExecToStack /OEM '"$INSTDIR\service\polynet.exe" install'
  Pop $0
  Pop $1
  SetOutPath "$TEMP" ; or else the folder is in use
  RMDir /r "$INSTDIR\service"
  ${If} $0 != 0
    RMDir "$INSTDIR" ; only if there is no app in it
    ; What polynet says about a later version helps only in a terminal.
    ${StrLoc} $2 $1 "--allow-older" ">"
    ${If} $2 == ""
      MessageBox MB_OK|MB_ICONSTOP "$(ServiceFailed)" /SD IDOK
    ${Else}
      MessageBox MB_OK|MB_ICONSTOP "$(LaterVersion)" /SD IDOK
    ${EndIf}
    SetErrorLevel 1
    Quit
  ${EndIf}

  SetDetailsPrint both
  DetailPrint "$(AppStep)"
  SetDetailsPrint listonly
  !insertmacro CloseApp
  SetOutPath "$INSTDIR"
  File "/oname=PolynetApp.exe" "${APP}"
  File "/oname=LICENSE.txt" "${LICENSE}"
  File "/oname=Licenses.txt" "${THIRD_PARTY}" ; the app opens it from its About dialog
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortCut "$SMPROGRAMS\Polynet.lnk" "$INSTDIR\PolynetApp.exe"

  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayName" "Polynet"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "DisplayIcon" '"$INSTDIR\PolynetApp.exe"'
  WriteRegStr HKLM "${UNINSTALL_KEY}" "Publisher" "Polynet"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKLM "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKLM "${UNINSTALL_KEY}" "EstimatedSize" "$0"
SectionEnd

; As the user, not as the administrator that the installer runs as.
Function OpenApp
  Exec '"$WINDIR\explorer.exe" "$INSTDIR\PolynetApp.exe"'
FunctionEnd

Function un.onInit
  SetRegView 64
  SetShellVarContext all
FunctionEnd

Function un.Ask
  !insertmacro MUI_HEADER_TEXT "$(UninstallTitle)" "$(UninstallText)"
  nsDialogs::Create 1018
  Pop $0
  ${NSD_CreateCheckbox} 0 0 100% 12u "$(UninstallData)"
  Pop $Checkbox
  GetDlgItem $0 $HWNDPARENT 1
  SendMessage $0 ${WM_SETTEXT} 0 "STR:$(UninstallButton)"
  nsDialogs::Show
FunctionEnd

Function un.Asked
  ${NSD_GetState} $Checkbox $DeletesData
FunctionEnd

Section "Uninstall"
  SetDetailsPrint both
  DetailPrint "$(UninstallService)"
  SetDetailsPrint listonly
  !insertmacro CloseApp
  ; Somebody may have uninstalled the service with the command line.
  ${If} ${FileExists} "$PROGRAMFILES64\Polynet\polynet.exe"
    StrCpy $2 ""
    ${If} $DeletesData == ${BST_CHECKED}
      StrCpy $2 " --purge"
    ${EndIf}
    ; A copy: Windows deletes no program that is running, so it would stay until
    ; the next restart.
    CreateDirectory "$INSTDIR\service"
    CopyFiles /SILENT "$PROGRAMFILES64\Polynet\polynet.exe" "$INSTDIR\service"
    nsExec::ExecToStack /OEM '"$INSTDIR\service\polynet.exe" uninstall$2'
    Pop $0
    Pop $1
    RMDir /r "$INSTDIR\service"
    ${If} $0 != 0
      MessageBox MB_OK|MB_ICONSTOP "$(UninstallFailed)" /SD IDOK
      SetErrorLevel 1
      Quit
    ${EndIf}
  ${EndIf}
  ${If} $DeletesData == ${BST_CHECKED}
    ; What the app keeps for this user, or for the administrator whose password a
    ; standard user has entered. This runs with more rights than whoever can change
    ; that folder, so it deletes files by their names, and never what is in a folder.
    ; The log is where MyGo writes why the app crashed.
    SetShellVarContext current
    Delete "$APPDATA\Polynet\preferences.json"
    Delete "$APPDATA\Polynet\logs\crash.log"
    RMDir "$APPDATA\Polynet\logs"
    RMDir "$APPDATA\Polynet"
    SetShellVarContext all
  ${EndIf}
  Delete "$SMPROGRAMS\Polynet.lnk"
  DeleteRegKey HKLM "${UNINSTALL_KEY}"
  Delete "$INSTDIR\PolynetApp.exe"
  Delete "$INSTDIR\LICENSE.txt"
  Delete "$INSTDIR\Licenses.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd

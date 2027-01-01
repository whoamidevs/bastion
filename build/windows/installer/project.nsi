Unicode true
# Установщик Bastion Terminal для Windows. Этот файл хранится в UTF-8 с BOM: без него
# makensis на Windows прочитает русский текст в кодировке системы.
#
# Сначала: node build/windows/fetch-tor.mjs (скачивает Tor в папку tor рядом)
# Сборка: wails build -platform windows/amd64,windows/arm64 -nsis -installscope user
# (wails_tools.nsh рядом Wails создаёт сам при каждой такой сборке.)

!define PRODUCT_EXECUTABLE "BastionTerminal.exe"
!define UNINST_KEY_NAME "BastionTerminal"
!include "wails_tools.nsh"
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "nsDialogs.nsh"
!include "FileFunc.nsh"
!include "Sections.nsh"

# 1, если установщик запустил сам Bastion Terminal, чтобы обновиться (ключ /UPDATE):
# вопросов нет, видно только ход установки, в конце Bastion Terminal открывается снова.
Var Updating

VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"
VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Setup"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

ManifestDPIAware true
ManifestSupportedOS all
SetCompressor /SOLID lzma

Name "${INFO_PRODUCTNAME}"
!if "${ARCH}" == "amd64_arm64"
  OutFile "..\..\bin\Bastion-Terminal-Setup-${INFO_PRODUCTVERSION}.exe"
!else
  OutFile "..\..\bin\Bastion-Terminal-Setup-${INFO_PRODUCTVERSION}-${ARCH}.exe"
!endif

!if /FileExists "tor\tor.exe"
!else
  !error "Нет папки tor: запустите node build/windows/fetch-tor.mjs"
!endif

# Ставится для текущего пользователя: права администратора не нужны.
!ifndef WAILS_INSTALL_SCOPE
  !error "Собирайте установщик с флагом -installscope user"
!endif
InstallDir "$LOCALAPPDATA\Programs\${INFO_PRODUCTNAME}"
# Обновление ставится туда же, куда программу поставили в прошлый раз.
InstallDirRegKey HKCU "Software\${INFO_PRODUCTNAME}" "InstallDir"

# Класс окна приложения, задан в main.go (WindowClassName).
!define APP_WINDOW "BastionTerminalWindow"

# До версии 0.3.1 программа называлась Bastion и стояла в Programs\Bastion. Так
# же называется и браузер Bastion: та же папка, тот же bastion.exe, те же ярлыки,
# а его данные лежат в $LOCALAPPDATA\Bastion\data. Поэтому прежняя версия
# убирается только там, где браузера нет.
!define OLD_WINDOW "BastionWindow"
!define OLD_UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\BastionBastion"
Var OldDir

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "$(WelcomeTitle)"
!define MUI_WELCOMEPAGE_TEXT "$(WelcomeText)"
!define MUI_FINISHPAGE_RUN "$INSTDIR\${PRODUCT_EXECUTABLE}"
!define MUI_FINISHPAGE_RUN_TEXT "$(RunNow)"

!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipInUpdate
!insertmacro MUI_PAGE_WELCOME
!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipInUpdate
!insertmacro MUI_PAGE_DIRECTORY
!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipInUpdate
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!define MUI_PAGE_CUSTOMFUNCTION_PRE SkipInUpdate
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_COMPONENTS
!insertmacro MUI_UNPAGE_INSTFILES

# Язык выбирается по языку Windows; если он не подходит — первый в списке.
!insertmacro MUI_LANGUAGE "Russian"
!insertmacro MUI_LANGUAGE "English"

LangString WelcomeTitle ${LANG_RUSSIAN} "Установка Bastion Terminal"
LangString WelcomeTitle ${LANG_ENGLISH} "Install Bastion Terminal"
LangString WelcomeText ${LANG_RUSSIAN} "Bastion Terminal подключается к вашим серверам по SSH — напрямую, через прокси или Tor — и помогает закрыть дыры в их защите.$\r$\n$\r$\nПрава администратора не нужны: программа ставится только для вас.$\r$\n$\r$\nЕсли Bastion Terminal уже установлен, он обновится. Серверы и настройки останутся."
LangString WelcomeText ${LANG_ENGLISH} "Bastion Terminal connects to your servers over SSH — directly, through a proxy or Tor — and helps you secure them.$\r$\n$\r$\nNo administrator rights are needed: it is installed just for you.$\r$\n$\r$\nAn existing Bastion Terminal is updated; your servers and settings stay."
LangString RunNow ${LANG_RUSSIAN} "Открыть Bastion Terminal"
LangString RunNow ${LANG_ENGLISH} "Open Bastion Terminal"
LangString SecApp ${LANG_RUSSIAN} "Bastion Terminal"
LangString SecApp ${LANG_ENGLISH} "Bastion Terminal"
LangString SecDesktop ${LANG_RUSSIAN} "Значок на рабочем столе"
LangString SecDesktop ${LANG_ENGLISH} "Desktop shortcut"
LangString SecData ${LANG_RUSSIAN} "Удалить серверы, настройки и журнал"
LangString SecData ${LANG_ENGLISH} "Delete servers, settings and journal"
LangString CloseApp ${LANG_RUSSIAN} "Bastion Terminal сейчас открыт. Он закроется, а подключения к серверам и передача файлов прервутся. Продолжить?"
LangString CloseApp ${LANG_ENGLISH} "Bastion Terminal is running. It will be closed; server connections and file transfers will stop. Continue?"
LangString CloseOld ${LANG_RUSSIAN} "Открыта прежняя версия программы, Bastion. Она закроется, а подключения к серверам и передача файлов прервутся. Продолжить?"
LangString CloseOld ${LANG_ENGLISH} "The former version, Bastion, is running. It will be closed; server connections and file transfers will stop. Continue?"
LangString StillOpen ${LANG_RUSSIAN} "Bastion Terminal не закрылся. Закройте его сами и нажмите «Повтор»."
LangString StillOpen ${LANG_ENGLISH} "Bastion Terminal did not close. Close it yourself and press Retry."
LangString NoFile ${LANG_RUSSIAN} "Не удалось записать файл Bastion Terminal. Возможно, его держит антивирус или у вас нет прав на эту папку."
LangString NoFile ${LANG_ENGLISH} "Could not write the Bastion Terminal program file. An antivirus may be holding it, or you may not write to this folder."
LangString NoWebView ${LANG_RUSSIAN} "Не удалось установить компонент Microsoft WebView2 — без него Bastion Terminal не откроется. Проверьте интернет: при первом запуске Bastion Terminal предложит установить его ещё раз."
LangString NoWebView ${LANG_ENGLISH} "Microsoft WebView2 could not be installed; Bastion Terminal needs it. Check your internet connection: Bastion Terminal will offer to install it again when it starts."
LangString GetWebView ${LANG_RUSSIAN} "Скачивается и ставится компонент Microsoft WebView2, это займёт около минуты…"
LangString GetWebView ${LANG_ENGLISH} "Downloading and installing Microsoft WebView2, this takes about a minute…"
LangString Warming ${LANG_RUSSIAN} "Подготовка к первому запуску…"
LangString Warming ${LANG_ENGLISH} "Preparing the first start…"
LangString OldWindows ${LANG_RUSSIAN} "Bastion Terminal работает на Windows 10 и новее."
LangString OldWindows ${LANG_ENGLISH} "Bastion Terminal needs Windows 10 or later."
LangString BadArch ${LANG_RUSSIAN} "Этот установщик не подходит для процессора вашего компьютера."
LangString BadArch ${LANG_ENGLISH} "This installer does not support your computer's processor."

!define WAILS_INSTALL_WEBVIEW_DETAILPRINT "$(GetWebView)"
!define WAILS_WIN10_REQUIRED "$(OldWindows)"
!define WAILS_ARCHITECTURE_NOT_SUPPORTED "$(BadArch)"

# Просит открытый Bastion Terminal закрыться (как крестиком) и ждёт до 10 секунд.
!macro closeWindow function window question
Function ${function}
  FindWindow $0 "${window}"
  ${If} $0 = 0
    Return
  ${EndIf}
  ${If} $Updating = 1
    Goto close # согласие уже дано в самом Bastion Terminal
  ${EndIf}
  MessageBox MB_OKCANCEL|MB_ICONQUESTION "${question}" /SD IDOK IDOK close
  Abort
  close:
  FindWindow $0 "${window}"
  ${If} $0 <> 0
    SendMessage $0 ${WM_CLOSE} 0 0 /TIMEOUT=5000
  ${EndIf}
  StrCpy $1 0
  ${Do}
    Sleep 250
    FindWindow $0 "${window}"
    IntOp $1 $1 + 1
    ${If} $0 = 0
      ${ExitDo}
    ${EndIf}
  ${LoopUntil} $1 > 40
  ${If} $0 <> 0
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$(StillOpen)" /SD IDCANCEL IDRETRY close
    SetErrorLevel 66
    Abort
  ${EndIf}
  Sleep 500 # окно уже закрыто, процессу нужно мгновение, чтобы отпустить файл
FunctionEnd
!macroend
!insertmacro closeWindow CloseApp "${APP_WINDOW}" "$(CloseApp)"
!insertmacro closeWindow un.CloseApp "${APP_WINDOW}" "$(CloseApp)"
!insertmacro closeWindow CloseOld "${OLD_WINDOW}" "$(CloseOld)"

# Окно исчезает раньше, чем завершается процесс, а встроенный Tor после
# аварии закрывается сам через 15 секунд. Ждёт до 25 секунд, пока файл $2 можно
# будет заменить.
!macro waitFile un
Function ${un}WaitFile
  StrCpy $1 0
  ${Do}
    ${IfNot} ${FileExists} "$2"
      Return
    ${EndIf}
    ClearErrors
    FileOpen $0 "$2" a
    ${IfNot} ${Errors}
      FileClose $0
      Return
    ${EndIf}
    Sleep 500
    IntOp $1 $1 + 1
  ${LoopUntil} $1 > 50
FunctionEnd
!macroend
!insertmacro waitFile ""
!insertmacro waitFile "un."

# Убирает прежнюю версию. Её серверы и настройки к этому времени уже перенесла
# новая (запуск с --warm); сами файлы с ними остаются, где были.
Function RemoveOld
  ReadRegStr $0 HKCU "${OLD_UNINST_KEY}" "UninstallString"
  ReadRegStr $OldDir HKCU "Software\Bastion" "InstallDir"
  ${If} $0 == ""
  ${OrIf} $OldDir == ""
    Return
  ${EndIf}

  # Прежний удалятор стёр бы и данные браузера, поэтому он уходит всегда.
  ${If} $OldDir != $INSTDIR
    Delete "$OldDir\uninstall.exe"
  ${EndIf}
  DeleteRegKey HKCU "${OLD_UNINST_KEY}"
  DeleteRegValue HKCU "Software\Bastion" "InstallDir"
  DeleteRegKey /ifempty HKCU "Software\Bastion"

  # unins000.exe — удалятор браузера: значит, он стоит в этой же папке.
  ${IfNot} ${FileExists} "$OldDir\unins*.exe"
    StrCpy $2 "$OldDir\Bastion.exe"
    Call WaitFile
    Delete "$OldDir\Bastion.exe"
    ${If} $OldDir != $INSTDIR
      StrCpy $2 "$OldDir\tor\tor.exe"
      Call WaitFile
      RMDir /r "$OldDir\tor"
      RMDir "$OldDir"
    ${EndIf}
    ${IfNot} ${FileExists} "$LOCALAPPDATA\Bastion\data\*.*"
      Delete "$SMPROGRAMS\Bastion.lnk"
      Delete "$DESKTOP\Bastion.lnk"
      RMDir /r "$LOCALAPPDATA\Bastion\Tor"
    ${EndIf}
  ${EndIf}
FunctionEnd

Function SkipInUpdate
  ${If} $Updating = 1
    Abort
  ${EndIf}
FunctionEnd

Section "$(SecApp)" SEC_APP
  SectionIn RO
  SetRegView 64
  SetShellVarContext current
  Call CloseApp
  Call CloseOld
  StrCpy $2 "$INSTDIR\${PRODUCT_EXECUTABLE}"
  Call WaitFile
  StrCpy $2 "$INSTDIR\tor\tor.exe"
  Call WaitFile

  !insertmacro wails.webview2runtime
  ${If} $0 == ""
    ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
    ${If} $0 == ""
      ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}" "pv"
    ${EndIf}
    ${If} $0 == ""
      MessageBox MB_OK|MB_ICONEXCLAMATION "$(NoWebView)" /SD IDOK
    ${EndIf}
  ${EndIf}

  SetOutPath $INSTDIR
  SetOverwrite try
  ClearErrors
  !insertmacro wails.files
  SetOutPath "$INSTDIR\tor"
  File "tor\*.*"
  SetOutPath "$INSTDIR\tor\licenses"
  File "tor\licenses\*.*"
  SetOutPath $INSTDIR # рабочая папка ярлыков
  ${If} ${Errors}
    MessageBox MB_OK|MB_ICONSTOP "$(NoFile)" /SD IDOK
    SetErrorLevel 67
    Abort
  ${EndIf}

  CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  WriteRegStr HKCU "Software\${INFO_PRODUCTNAME}" "InstallDir" "$INSTDIR"
  !insertmacro wails.writeUninstaller

  # Первый запуск WebView2 в новом профиле длится несколько секунд. Bastion Terminal
  # проходит его здесь, невидимо, и сам закрывается (не дольше 30 секунд).
  ${If} $Updating <> 1
    DetailPrint "$(Warming)"
    ExecWait '"$INSTDIR\${PRODUCT_EXECUTABLE}" --warm'
    Call RemoveOld
  ${EndIf}
SectionEnd

Section "$(SecDesktop)" SEC_DESKTOP
  SetShellVarContext current
  CreateShortcut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
SectionEnd

Function .onInit
  !insertmacro wails.checkArchitecture
  StrCpy $Updating 0
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/UPDATE" $1
  ${IfNot} ${Errors}
    StrCpy $Updating 1
    SetAutoClose true
    # Если значок с рабочего стола убрали, обновление его не возвращает.
    !insertmacro UnselectSection ${SEC_DESKTOP}
  ${EndIf}
FunctionEnd

Function .onInstSuccess
  ${If} $Updating = 1
    Exec '"$INSTDIR\${PRODUCT_EXECUTABLE}"'
  ${EndIf}
FunctionEnd

# Не получилось (причина уже показана): открывается прежняя версия.
Function .onInstFailed
  ${If} $Updating = 1
  ${AndIf} ${FileExists} "$INSTDIR\${PRODUCT_EXECUTABLE}"
    Exec '"$INSTDIR\${PRODUCT_EXECUTABLE}"'
  ${EndIf}
FunctionEnd

Section "un.$(SecApp)" UNSEC_APP
  SectionIn RO
  SetShellVarContext current
  Call un.CloseApp
  StrCpy $2 "$INSTDIR\tor\tor.exe"
  Call un.WaitFile

  # Только свои файлы, без RMDir /r: папку установки выбирает пользователь,
  # и в ней может лежать что-то ещё.
  Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
  RMDir /r "$INSTDIR\tor" # целиком создана установщиком
  RMDir /r "$LOCALAPPDATA\${INFO_PRODUCTNAME}\Tor" # кеш сети Tor, без данных пользователя
  Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
  Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"
  !insertmacro wails.deleteUninstaller
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "Software\${INFO_PRODUCTNAME}"
SectionEnd

# Выключено по умолчанию. Пароли в диспетчере учётных данных не трогаются.
Section /o "un.$(SecData)" UNSEC_DATA
  SetShellVarContext current
  RMDir /r "$APPDATA\${INFO_PRODUCTNAME}"
  RMDir /r "$LOCALAPPDATA\${INFO_PRODUCTNAME}"

  # То же самое от прежней версии, по именам: рядом могут быть данные браузера.
  Delete "$APPDATA\Bastion\settings.yaml"
  Delete "$APPDATA\Bastion\inventory.yaml"
  Delete "$APPDATA\Bastion\known_hosts"
  Delete "$APPDATA\Bastion\journal.jsonl"
  RMDir /r "$APPDATA\Bastion\playbooks"
  RMDir /r "$APPDATA\Bastion\reports"
  RMDir /r "$APPDATA\Bastion\logs"
  RMDir /r "$APPDATA\Bastion\state"
  RMDir "$APPDATA\Bastion"
  ${IfNot} ${FileExists} "$LOCALAPPDATA\Bastion\data\*.*"
    RMDir /r "$LOCALAPPDATA\Bastion\WebView2"
    RMDir /r "$LOCALAPPDATA\Bastion\Tor"
    RMDir "$LOCALAPPDATA\Bastion"
  ${EndIf}
SectionEnd

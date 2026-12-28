; NSIS Installer Script for Social Media Auto Video Uploader (Windows 10/11 64-bit)
!include "MUI2.nsh"

!define APP_NAME "Social Media Auto Video Uploader"
!define APP_EXE "SocialMediaAutoVideoUploader.exe"
!define APP_VERSION "1.0.0"
!define INSTALLER_NAME "Social-Media-Auto-Video-Uploader-Setup-x64.exe"
!define REG_UNINSTALL "Software\Microsoft\Windows\CurrentVersion\Uninstall\SocialMediaAutoVideoUploader"

Name "${APP_NAME} ${APP_VERSION}"
OutFile "${INSTALLER_NAME}"
InstallDir "$LOCALAPPDATA\Programs\SocialMediaAutoVideoUploader"
InstallDirRegKey HKCU "${REG_UNINSTALL}" "InstallLocation"
RequestExecutionLevel user

!define MUI_ABORTWARNING
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_RUN "$INSTDIR\${APP_EXE}"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Section "MainApplication" SecMain
  SetOutPath "$INSTDIR"
  File "..\apps\desktop-windows\build\bin\${APP_EXE}"

  ; Optional bundled FFmpeg / FFprobe binaries if staged in installer\bin
  !if /fileexists "bin\ffmpeg.exe"
    File "bin\ffmpeg.exe"
  !endif
  !if /fileexists "bin\ffprobe.exe"
    File "bin\ffprobe.exe"
  !endif

  ; Preserve customer AppData directory across upgrades
  CreateDirectory "$APPDATA\SocialMediaAutoVideoUploader"

  ; Start Menu & Desktop Shortcuts
  CreateDirectory "$SMPROGRAMS\${APP_NAME}"
  CreateShortCut "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}"
  CreateShortCut "$DESKTOP\${APP_NAME}.lnk" "$INSTDIR\${APP_EXE}"

  ; Uninstaller & Version Registry
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  WriteRegStr HKCU "${REG_UNINSTALL}" "DisplayName" "${APP_NAME}"
  WriteRegStr HKCU "${REG_UNINSTALL}" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKCU "${REG_UNINSTALL}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${REG_UNINSTALL}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${REG_UNINSTALL}" "NoModify" 1
  WriteRegDWORD HKCU "${REG_UNINSTALL}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  Delete "$INSTDIR\${APP_EXE}"
  Delete "$INSTDIR\ffmpeg.exe"
  Delete "$INSTDIR\ffprobe.exe"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  Delete "$DESKTOP\${APP_NAME}.lnk"
  Delete "$SMPROGRAMS\${APP_NAME}\${APP_NAME}.lnk"
  RMDir "$SMPROGRAMS\${APP_NAME}"

  DeleteRegKey HKCU "${REG_UNINSTALL}"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "SocialMediaAutoVideoUploader"
SectionEnd

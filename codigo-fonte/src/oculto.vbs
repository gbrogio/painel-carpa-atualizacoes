' Roda um script PowerShell sem abrir janela
If WScript.Arguments.Count < 1 Then WScript.Quit
Set sh = CreateObject("WScript.Shell")
sh.Run "powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File """ & WScript.Arguments(0) & """", 0, False

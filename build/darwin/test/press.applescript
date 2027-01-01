-- Presses the button with the given name in the window of a process.
on run {pid, label}
	tell application "System Events"
		set p to first process whose unix id is (pid as integer)
		set frontmost of p to true
		repeat with e in (entire contents of window 1 of p)
			try
				if role of e is "AXButton" and ((name of e as text) contains label or (description of e as text) contains label) then
					perform action "AXPress" of e
					return "pressed"
				end if
			end try
		end repeat
	end tell
	error "no button " & label
end run

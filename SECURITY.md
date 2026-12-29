# Security

widecheck runs the program you give it, with your environment and your rights, several times and in parallel. It never presses Enter unless you ask for it with `--before`. It opens no network connection itself and collects nothing. The program under test may do both.

What the program prints is treated as untrusted: control characters never reach the report.

`--save-raw` writes everything the program printed to files. Look at them before you share them.

Please report a vulnerability through "Report a vulnerability" on the Security tab of the repository, not in a public issue.

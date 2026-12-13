# 0212: While a curtain is up, revier's top-bar extension turns off the shell's "is ready" notices, and turns them on again a short wait after the last curtain closes.

Each window a restore opens maps under the focused, always-on-top curtain, is
refused the focus, and gets an "is ready" notice. The extension knows a
curtain by its class, so revier calls nothing, and a revier that dies takes
its curtains, and so the hush, with it. The wait covers a workspace window that maps late.
Rejected: a lease revier opens over D-Bus, because the curtain's lifetime says the same.
Rejected: Do Not Disturb, because it hides only banners and a crash leaves it on.
Rejected: no focus request from kitty, because the curtain alone marks each window.

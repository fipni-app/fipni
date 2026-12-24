# The logo

Everything that shows Fipni's logo takes it from this folder.

**To exchange it:**

1. Replace `logo.svg` (in color) and `logo-mono.svg` (the same shape in one color).
2. Run `logo/make.sh`. It needs [ImageMagick](https://imagemagick.org) 7.
3. Look at `look.png`. It shows the icon of the tray in its three states, at the real sizes and enlarged, on a dark and on a
   light bar. If the line or the "!" hides too much of the new logo, move it at the top of `make.sh` and run it again.
4. Commit the whole folder.

A test fails when the logo was exchanged and `make.sh` was not run. The other files here are made by it: do not change them by hand.

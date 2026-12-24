#!/usr/bin/env bash
# Makes the pictures of the tray's icon and the READMEs' header from the logo. Run it after you
# have exchanged the logo, look at look.png, and commit the whole folder:
#
#   logo/make.sh
#
# To exchange the logo, replace these two files and nothing else:
#
#   logo.svg       the logo in its colors
#   logo-mono.svg  the same shape in one color, whichever; it is made gray here
#
# It needs ImageMagick 7 with librsvg ("magick -version" must name rsvg). Only this script
# does: building Fipni does not, as the pictures are kept in the repository.
#
# What it makes, each as a PNG for Linux and an ICO for Windows:
#
#   on       the logo
#   off      gray, with a line through it
#   stopped  gray, with a "!": Fipni stopped by itself
#
# The three differ in shape and not only in color, so that they can be told apart without it.
#
# And for the top of README.md and docs/es/README.md, the logo with the word "Fipni" next to it:
#
#   wordmark-light.svg  dark letters, for GitHub's light theme
#   wordmark-dark.svg   white letters, for its dark one
#
# look.png shows all of them: the three at their real sizes, and enlarged, on a dark and on a
# light bar, and under them the two for the READMEs.
set -euo pipefail
cd "$(dirname "$0")"

gray='#8b93a1' amber='#f5a623' dark='#1c1d21'
# Where the line and the "!" are, on a picture that is 1000 wide and high: from the lower
# left to the upper right, and at the lower left. There they leave the most of this logo.
# Another one may want other places.
line='100,900 900,130' line_width=88 line_gap=60
badge_x=232 badge_y=764 badge_r=232 badge_gap=50

# The word "Fipni" as shapes, so that no font has to be there when it is shown. They are the
# letters of Plus Jakarta Sans Bold (its license, the SIL Open Font License, allows that), a
# little closer together. The logo next to them is made 218 high, the word begins 144 after it,
# and its "p" reaches down to 240.
word='M0 197V37.5H106.5V63.2H29.2V107.4H96.9V133.1H29.2V197ZM117.8 197V80.6H145.9V197ZM117.8 67.4V37.5H145.9V67.4ZM166.4 239.8V80.6H192.9V103.7L190.2 97.8Q196.2 88.5 206.5 83.3Q216.9 78 230.2 78Q246.8 78 260.1 86.1Q273.4 94.2 281.2 107.9Q289 121.6 289 138.8Q289 155.8 281.3 169.6Q273.6 183.5 260.3 191.5Q247 199.6 230.1 199.6Q217.4 199.6 206.8 194.6Q196.2 189.6 190 180.1L194.5 174.5V239.8ZM226.9 173.9Q236.6 173.9 244 169.4Q251.4 164.9 255.6 156.9Q259.8 149 259.8 138.8Q259.8 128.6 255.6 120.7Q251.4 112.9 244 108.3Q236.6 103.7 226.9 103.7Q217.6 103.7 210.2 108.2Q202.9 112.7 198.7 120.7Q194.5 128.6 194.5 138.8Q194.5 149 198.7 156.9Q202.9 164.9 210.2 169.4Q217.6 173.9 226.9 173.9ZM304.9 197V80.6H331.5V103.5L329.3 99.5Q333.4 88.8 342.6 83.4Q351.9 78 364.3 78Q377.3 78 387.2 83.6Q397.1 89.2 402.7 99.1Q408.3 109 408.3 122V197H380.2V128.7Q380.2 120.9 377.2 115.4Q374.3 109.9 369 106.8Q363.7 103.7 356.7 103.7Q349.8 103.7 344.4 106.8Q339 109.9 336 115.4Q333.1 121 333.1 128.7V197ZM426.6 197V80.6H454.7V197ZM426.6 67.4V37.5H454.7V67.4Z'
logo_high=218 word_after=144 word_wide=455 all_high=240

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# large FILE OUT: the logo cut to its edges, as large as fits into the square.
large() {
	magick -background none -density 600 "$1" -trim +repage -resize 1000x1000 -gravity center -extent 1000x1000 "PNG32:$2"
}
large logo.svg "$work/on.png"
large logo-mono.svg "$work/mono.png"
magick "$work/mono.png" -fill "$gray" -colorize 100 "PNG32:$work/gray.png"

# without PICTURE SHAPE...: the picture with a shape cut out of it.
without() {
	local picture=$1
	shift
	magick "$picture" \( -size 1000x1000 xc:none "$@" \) -compose DstOut -composite PNG32:-
}
drawn=(-fill none -stroke "$gray" -strokewidth "$line_width" -draw "stroke-linecap round line $line")
without "$work/gray.png" -fill none -stroke black -strokewidth $((line_width + 2 * line_gap)) -draw "stroke-linecap round line $line" |
	magick - "${drawn[@]}" "PNG32:$work/off.png"

circle() { echo "circle $badge_x,$badge_y $((badge_x + $1)),$badge_y"; }
r=$badge_r
without "$work/gray.png" -fill black -draw "$(circle $((r + badge_gap)))" |
	magick - -fill "$amber" -draw "$(circle "$r")" -fill "$dark" \
		-draw "roundrectangle $((badge_x - r * 17 / 100)),$((badge_y - r * 62 / 100)) $((badge_x + r * 17 / 100)),$((badge_y + r * 16 / 100)) 24,24" \
		-draw "circle $badge_x,$((badge_y + r * 50 / 100)) $((badge_x + r * 20 / 100)),$((badge_y + r * 50 / 100))" "PNG32:$work/stopped.png"

# Without the date and the like, so that the same logo gives the same files.
plain=(-strip -define png:exclude-chunks=date,time,tIME,tEXt)
for name in on off stopped; do
	magick "$work/$name.png" -resize 64x64 "${plain[@]}" "PNG32:$name.png"
	sizes=()
	for size in 16 20 24 32 40 48 64; do
		magick "$work/$name.png" -resize "${size}x$size" "${plain[@]}" "PNG32:$work/$name-$size.png"
		sizes+=("$work/$name-$size.png")
	done
	magick "${sizes[@]}" "$name.ico"
done

# The logo goes into the header as it is, cut to its edges: where these are is measured.
logo=$(tr '\r\n' '  ' <logo.svg)
[[ $logo =~ \<svg[^\>]*viewBox=\"([^\"]+)\"[^\>]*\>(.*)\</svg\> ]] || { echo "logo.svg has no viewBox." >&2; exit 1; }
box=${BASH_REMATCH[1]} shapes=${BASH_REMATCH[2]}
# From the size of the whole picture and that of what is seen in it: where the picture goes, and
# where the word.
read -r x y wide high at all_wide < <(magick -background none -density 768 logo.svg -format '%w %h %@' info: |
	tr 'x+' '  ' | awk -v high=$logo_high -v after=$word_after -v word=$word_wide '
		{ k = high / $4; at = $3 * k + after; print -$5 * k, -$6 * k, $1 * k, $2 * k, at, at + word }')
for theme in light:#15171c dark:#ffffff; do
	cat >"wordmark-${theme%:*}.svg" <<-END
		<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 $all_wide $all_high" width="$all_wide" height="$all_high"><svg x="$x" y="$y" width="$wide" height="$high" viewBox="$box">$shapes</svg><path fill="${theme#*:}" transform="translate($at)" d="$word"/></svg>
	END
done

# The tray hands one picture over, and the desktop makes it smaller: Linux from the 64 pixels,
# Windows from the 32. So that is what is shown here, and not the drawing at each size.
for bar in '#1d2126' '#eceff2'; do
	row=()
	for size in 16 22 32; do
		for name in on off stopped; do
			from=64
			[ "$size" = 16 ] && from=32
			magick "$work/$name.png" -resize "${from}x$from" -resize "${size}x$size" "PNG32:$work/small.png"
			magick -size 64x130 "xc:$bar" "$work/small.png" -gravity center -composite "$work/r$size-$name.png"
			magick "$work/small.png" -filter point -resize 128x128 "$work/z.png"
			magick -size 136x130 "xc:$bar" "$work/z.png" -gravity center -composite "$work/z$size-$name.png"
			row+=("$work/r$size-$name.png" "$work/z$size-$name.png")
		done
	done
	magick "${row[@]}" +append "$work/bar-${bar#?}.png"
done
# Under them the header, 64 high as in the READMEs, on the two colors of GitHub's pages.
for theme in light:#ffffff dark:#0d1117; do
	magick -background none -density 384 "wordmark-${theme%:*}.svg" -resize x64 "$work/word.png"
	magick -size 900x112 "xc:${theme#*:}" "$work/word.png" -gravity center -composite "$work/header-${theme%:*}.png"
done
magick "$work"/header-light.png "$work"/header-dark.png +append "$work/header.png"
magick "$work"/bar-*.png "$work/header.png" -append "${plain[@]}" look.png

# So that a test can tell when the logo was exchanged and this was not run.
sha256sum logo.svg logo-mono.svg make.sh >made-from.txt
echo "Made. Now look at logo/look.png: can the three be told apart at the smallest size, and is the header right?"

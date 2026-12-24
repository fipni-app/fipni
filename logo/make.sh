#!/usr/bin/env bash
# Makes the pictures of the tray's icon from the logo. Run it after you have exchanged the
# logo, look at look.png, and commit the whole folder:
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
# look.png shows them at their real sizes, and enlarged, on a dark and on a light bar.
set -euo pipefail
cd "$(dirname "$0")"

gray='#8b93a1' amber='#f5a623' dark='#1c1d21'
# Where the line and the "!" are, on a picture that is 1000 wide and high: from the lower
# left to the upper right, and at the lower left. There they leave the most of this logo.
# Another one may want other places.
line='100,900 900,130' line_width=88 line_gap=60
badge_x=232 badge_y=764 badge_r=232 badge_gap=50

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
magick "$work"/bar-*.png -append "${plain[@]}" look.png

# So that a test can tell when the logo was exchanged and this was not run.
sha256sum logo.svg logo-mono.svg make.sh >made-from.txt
echo "Made. Now look at logo/look.png: can the three be told apart at the smallest size?"

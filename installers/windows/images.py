"""Makes the icon and the picture at the side of Kairos-Setup.exe from the logo."""
import sys
from pathlib import Path

from PIL import Image

icons, out = map(Path, sys.argv[1:])
logo = Image.open(icons / 'icon-128.png').convert('RGBA')
sizes = [Image.open(icons / f'icon-{n}.png').convert('RGBA') for n in (16, 32, 48)]
logo.save(out / 'kairos.ico', sizes=[(16, 16), (32, 32), (48, 48), (128, 128)], append_images=sizes)

# Four times the size NSIS draws at 100%, for sharp screens.
side = Image.new('RGB', (656, 1256), '#1a2a6c')
big = logo.resize((384, 384), Image.LANCZOS)
side.paste(big, (136, 280), big)
side.save(out / 'side.bmp')

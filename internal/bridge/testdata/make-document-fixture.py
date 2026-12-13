"""Reproduce the two-page, synthetic attachment fixture (development only)."""
from pathlib import Path

from PIL import Image, ImageDraw
from reportlab.lib.utils import ImageReader
from reportlab.pdfgen import canvas


pdf = canvas.Canvas(str(Path(__file__).with_name("document-two-pages.pdf")),
                    pagesize=(300, 240), invariant=1)
pdf.setTitle("Kobashi attachment test")
pdf.setFont("Helvetica-Bold", 17)
pdf.drawString(22, 185, "Page 1: ORCHID 724")
pdf.setFillColorRGB(0.82, 0.12, 0.10)
pdf.rect(90, 58, 120, 70, fill=1, stroke=0)
pdf.showPage()
# The second page has no PDF text operators, like a scan.
scan = Image.new("RGB", (600, 480), "white")
ink = ImageDraw.Draw(scan)
ink.text((40, 70), "Page 2: JADE 381", fill="black", font_size=32)
ink.ellipse((185, 210, 405, 380), fill=(20, 130, 65))
pdf.drawImage(ImageReader(scan), 0, 0, width=300, height=240)
pdf.showPage()
pdf.save()

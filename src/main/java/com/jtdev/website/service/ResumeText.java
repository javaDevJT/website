package com.jtdev.website.service;

import org.apache.pdfbox.Loader;
import org.apache.pdfbox.contentstream.operator.color.SetNonStrokingColor;
import org.apache.pdfbox.contentstream.operator.color.SetNonStrokingColorN;
import org.apache.pdfbox.contentstream.operator.color.SetNonStrokingColorSpace;
import org.apache.pdfbox.contentstream.operator.color.SetNonStrokingDeviceCMYKColor;
import org.apache.pdfbox.contentstream.operator.color.SetNonStrokingDeviceGrayColor;
import org.apache.pdfbox.contentstream.operator.color.SetNonStrokingDeviceRGBColor;
import org.apache.pdfbox.contentstream.operator.text.SetTextRenderingMode;
import org.apache.pdfbox.pdmodel.PDDocument;
import org.apache.pdfbox.pdmodel.font.PDFont;
import org.apache.pdfbox.text.PDFTextStripper;
import org.apache.pdfbox.util.Matrix;
import org.apache.pdfbox.util.Vector;

import java.io.IOException;
import java.util.ArrayList;
import java.util.List;

final class ResumeText extends PDFTextStripper {
    private ResumeText() {
        setSortByPosition(true);
        setLineSeparator("\n");
        setParagraphStart("\n\n");
        addOperator(new SetTextRenderingMode(this));
        addOperator(new SetNonStrokingColorSpace(this));
        addOperator(new SetNonStrokingColor(this));
        addOperator(new SetNonStrokingColorN(this));
        addOperator(new SetNonStrokingDeviceRGBColor(this));
        addOperator(new SetNonStrokingDeviceGrayColor(this));
        addOperator(new SetNonStrokingDeviceCMYKColor(this));
    }

    // This résumé uses white paper. PDFTextStripper would also return white and unpainted text.
    @Override
    protected void showGlyph(Matrix matrix, PDFont font, int code, Vector displacement) throws IOException {
        var graphics = getGraphicsState();
        var mode = graphics.getTextState().getRenderingMode();
        if (mode.isStroke() || (mode.isFill() && graphics.getNonStrokingColor().toRGB() != 0xffffff)) {
            super.showGlyph(matrix, font, code, displacement);
        }
    }

    static String extract(byte[] pdf) throws IOException {
        try (PDDocument document = Loader.loadPDF(pdf)) {
            return format(new ResumeText().getText(document));
        }
    }

    // Preserve logical boundaries, leaving line wrapping to the visitor's terminal.
    static String format(String text) {
        List<String> blocks = new ArrayList<>();
        for (String block : text.replace("\r\n", "\n").split("\n(?:\\h*\n)+")) {
            String clean = block.strip().replaceAll("\\h*\n\\h*", "\n");
            if (clean.isEmpty()) continue;

            // Some list items in this PDF are separated by a zero-width space and a line break.
            boolean bullet = clean.startsWith("●") || clean.startsWith("•");
            if (bullet) {
                clean = clean.replaceAll("\u200b\n", "\n- ").replaceFirst("^[●•]", "-");
            }
            clean = clean.replace("\u200b", "");
            if (!clean.contains("@")) {
                clean = clean.replaceAll("\n(?!- |[A-Za-z]+ \\d{4} [-–] |\\d{4} [^\\n]+:)", " ");
            }
            blocks.add(clean);
        }
        if (blocks.isEmpty()) {
            return "Resume text unavailable. Run 'resume --download' to open the PDF.";
        }
        return String.join("\n\n", blocks).replace("\n\n- ", "\n- ");
    }
}

package com.jtdev.website.service;

import org.apache.pdfbox.pdmodel.PDDocument;
import org.apache.pdfbox.pdmodel.PDPage;
import org.apache.pdfbox.pdmodel.PDPageContentStream;
import org.apache.pdfbox.pdmodel.font.PDType1Font;
import org.apache.pdfbox.pdmodel.font.Standard14Fonts;
import org.apache.pdfbox.pdmodel.graphics.state.RenderingMode;
import org.junit.jupiter.api.Test;
import org.springframework.core.io.DefaultResourceLoader;

import java.awt.Color;
import java.io.ByteArrayOutputStream;
import java.io.IOException;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

class ResumeTextTest {
    @Test
    void joinsSoftWrapsWithoutFlatteningRolesOrListItems() {
        String text = ResumeText.format("Role | Employer and\r\nTeam\r\nMay 2024 - Present\r\n\r\n"
                + "●\u200b First item continues\r\non the next line.\u200b\r\nSecond item.\r\n\r\n• Third.");
        assertEquals("Role | Employer and Team\nMay 2024 - Present\n- First item continues on the next line."
                + "\n- Second item.\n- Third.", text);
        assertTrue(ResumeText.format(" \n\n ").contains("resume --download"));
    }

    @Test
    void skipsWhiteAndUnpaintedTextAndKeepsVisibleText() throws IOException {
        try (var doc = new PDDocument(); var buffer = new ByteArrayOutputStream()) {
            PDPage page = new PDPage();
            doc.addPage(page);
            try (var stream = new PDPageContentStream(doc, page)) {
                stream.beginText();
                stream.setFont(new PDType1Font(Standard14Fonts.FontName.HELVETICA), 12);
                stream.newLineAtOffset(50, 700);
                stream.showText("Visible");
                stream.setNonStrokingColor(Color.WHITE);
                stream.showText("White");
                stream.setNonStrokingColor(Color.BLACK);
                stream.setRenderingMode(RenderingMode.NEITHER);
                stream.showText("Unpainted");
                stream.endText();
            }
            doc.save(buffer);
            assertEquals("Visible", ResumeText.extract(buffer.toByteArray()));
        }
    }

    @Test
    void bundledResumeHasReadableParagraphsAndNoFixedWidthFrame() throws IOException {
        var service = new ContentService(new DefaultResourceLoader());
        String text = service.getResumeText();
        assertTrue(text.startsWith("Joshua Daniel Terk\n"));
        assertTrue(text.contains("\n\nExperience:\n\n"));
        assertTrue(text.contains("across Product Cybersecurity"));
        assertTrue(text.contains("\n- Acted as Scrum Master"));
        assertTrue(text.contains("Certificate Lifecycle Automation"));
        assertTrue(text.endsWith("requirements of your team."));
        assertFalse(text.matches("(?s).*[╔║╝\u200b].*"));
    }
}

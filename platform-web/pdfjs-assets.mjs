// Puts what pdf.js reads as a PDF asks for it under public/pdfjs, where
// this origin serves it (ADR-0387 decision 7).
import { copyPdfAssets } from "@garam/design/pdfjs-assets";

copyPdfAssets("public");

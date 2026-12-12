package pdfinvoice

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"eventkit/internal/domain"

	"github.com/go-pdf/fpdf"
)

type Seller struct {
	Name        string
	Street      string
	PostalCode  string
	City        string
	CountryCode string
}

func Generate(doc domain.Document, seller Seller) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	text := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetCompression(false)
	pdf.SetMargins(15, 15, 15)
	pdf.SetAutoPageBreak(true, 15)
	pdf.SetTitle(text(doc.Number), false)
	pdf.SetAuthor(text(seller.Name), false)
	pdf.AddPage()

	title := "INVOICE"
	if doc.Kind == "quote" {
		title = "QUOTE"
	}
	pdf.SetTextColor(29, 43, 62)
	pdf.SetFont("Arial", "B", 21)
	pdf.CellFormat(112, 11, title, "", 0, "L", false, 0, "")
	pdf.SetFont("Arial", "B", 10)
	pdf.SetTextColor(79, 104, 173)
	pdf.CellFormat(68, 11, text(doc.Number), "", 1, "R", false, 0, "")

	pdf.SetTextColor(105, 117, 132)
	pdf.SetFont("Arial", "", 9)
	pdf.CellFormat(90, 6, text("Issue date: "+doc.IssueDate), "", 0, "L", false, 0, "")
	dueDate := "—"
	if doc.DueDate != "" {
		dueDate = doc.DueDate
	}
	pdf.CellFormat(90, 6, text("Due date: "+dueDate), "", 1, "R", false, 0, "")

	pdf.Ln(8)
	top := pdf.GetY()
	pdf.SetXY(15, top)
	pdf.SetFont("Arial", "B", 9)
	pdf.SetTextColor(75, 88, 106)
	pdf.CellFormat(85, 6, "FROM", "", 0, "L", false, 0, "")
	pdf.SetXY(110, top)
	pdf.CellFormat(85, 6, "BILL TO", "", 1, "L", false, 0, "")

	pdf.SetFont("Arial", "B", 10)
	pdf.SetTextColor(41, 54, 72)
	pdf.SetXY(15, top+7)
	pdf.MultiCell(85, 5, text(seller.Name), "", "L", false)
	pdf.SetFont("Arial", "", 9)
	pdf.SetTextColor(100, 112, 127)
	sellerAddress := address(seller.Street, seller.PostalCode, seller.City, seller.CountryCode)
	pdf.SetXY(15, top+13)
	pdf.MultiCell(85, 5, text(sellerAddress), "", "L", false)

	pdf.SetFont("Arial", "B", 10)
	pdf.SetTextColor(41, 54, 72)
	pdf.SetXY(110, top+7)
	pdf.MultiCell(85, 5, text(doc.CustomerName), "", "L", false)
	pdf.SetFont("Arial", "", 9)
	pdf.SetTextColor(100, 112, 127)
	customerAddress := address(doc.Street, doc.PostalCode, doc.City, doc.CountryCode)
	if doc.CustomerEmail != "" {
		customerAddress += "\n" + doc.CustomerEmail
	}
	pdf.SetXY(110, top+13)
	pdf.MultiCell(85, 5, text(customerAddress), "", "L", false)

	pdf.SetY(top + 35)
	pdf.Ln(4)
	drawTableHeader(pdf, text(doc.Currency))

	groups := make(map[string][]domain.DocumentLine)
	for _, line := range doc.Lines {
		tag := strings.TrimSpace(line.Tag)
		if tag == "" {
			tag = "Untagged"
		}
		groups[tag] = append(groups[tag], line)
	}
	tags := make([]string, 0, len(groups))
	for tag := range groups {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	for _, tag := range tags {
		if pdf.GetY()+12 > 275 {
			pdf.AddPage()
			drawTableHeader(pdf, text(doc.Currency))
		}
		pdf.SetFont("Arial", "B", 9)
		pdf.SetTextColor(68, 83, 106)
		pdf.SetFillColor(242, 245, 249)
		pdf.CellFormat(180, 7, text(tag), "1", 1, "L", true, 0, "")
		for _, line := range groups[tag] {
			description := text(line.Description)
			descriptionLines := pdf.SplitText(line.Description, 90)
			rowHeight := float64(len(descriptionLines))*5 + 2
			if rowHeight < 8 {
				rowHeight = 8
			}
			if pdf.GetY()+rowHeight > 280 {
				pdf.AddPage()
				drawTableHeader(pdf, text(doc.Currency))
			}
			x, y := 15.0, pdf.GetY()
			pdf.SetDrawColor(228, 233, 239)
			pdf.SetFont("Arial", "", 9)
			pdf.SetTextColor(62, 74, 91)
			pdf.Rect(x, y, 95, rowHeight, "D")
			pdf.SetXY(x+2, y+1)
			pdf.MultiCell(91, 5, description, "", "L", false)

			pdf.SetXY(x+95, y)
			pdf.CellFormat(19, rowHeight, fmt.Sprint(line.Quantity), "1", 0, "C", false, 0, "")
			pdf.CellFormat(33, rowHeight, formatMoney(line.UnitCents, text(doc.Currency)), "1", 0, "R", false, 0, "")
			pdf.CellFormat(33, rowHeight, formatMoney(line.NetCents, text(doc.Currency)), "1", 1, "R", false, 0, "")
			pdf.SetY(y + rowHeight)
		}
	}

	if pdf.GetY()+35 > 280 {
		pdf.AddPage()
	}
	pdf.Ln(5)
	drawTotal(pdf, "Subtotal", doc.NetCents, text(doc.Currency), false)
	drawTotal(pdf, "Tax", doc.TaxCents, text(doc.Currency), false)
	drawTotal(pdf, "Total", doc.GrossCents, text(doc.Currency), true)

	var output bytes.Buffer
	if err := pdf.Output(&output); err != nil {
		return nil, fmt.Errorf("render PDF: %w", err)
	}
	return output.Bytes(), nil
}

func drawTableHeader(pdf *fpdf.Fpdf, currency string) {
	pdf.SetFont("Arial", "B", 8)
	pdf.SetTextColor(91, 104, 122)
	pdf.SetFillColor(248, 249, 251)
	pdf.CellFormat(95, 8, "DESCRIPTION", "1", 0, "L", true, 0, "")
	pdf.CellFormat(19, 8, "QTY", "1", 0, "C", true, 0, "")
	pdf.CellFormat(33, 8, "UNIT ("+currency+")", "1", 0, "R", true, 0, "")
	pdf.CellFormat(33, 8, "AMOUNT ("+currency+")", "1", 1, "R", true, 0, "")
}

func drawTotal(pdf *fpdf.Fpdf, label string, cents int64, currency string, emphasized bool) {
	pdf.SetX(105)
	if emphasized {
		pdf.SetFont("Arial", "B", 11)
		pdf.SetTextColor(37, 56, 83)
		pdf.SetFillColor(239, 243, 250)
		pdf.CellFormat(42, 9, label, "", 0, "L", true, 0, "")
		pdf.CellFormat(48, 9, formatMoney(cents, currency), "", 1, "R", true, 0, "")
		return
	}
	pdf.SetFont("Arial", "", 9)
	pdf.SetTextColor(100, 112, 127)
	pdf.CellFormat(42, 7, label, "", 0, "L", false, 0, "")
	pdf.CellFormat(48, 7, formatMoney(cents, currency), "", 1, "R", false, 0, "")
}

func address(street, postalCode, city, country string) string {
	lines := make([]string, 0, 3)
	if street != "" {
		lines = append(lines, street)
	}
	locality := strings.TrimSpace(strings.TrimSpace(postalCode) + " " + strings.TrimSpace(city))
	if locality != "" {
		lines = append(lines, locality)
	}
	if country != "" {
		lines = append(lines, country)
	}
	return strings.Join(lines, "\n")
}

func formatMoney(cents int64, currency string) string {
	return fmt.Sprintf("%d.%02d %s", cents/100, cents%100, currency)
}

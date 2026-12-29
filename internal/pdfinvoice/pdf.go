package pdfinvoice

import (
	"bytes"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"eventkit/internal/domain"

	"github.com/go-pdf/fpdf"
)

type Seller struct {
	Name               string
	Street             string
	PostalCode         string
	City               string
	CountryCode        string
	VATID              string
	Email              string
	Phone              string
	IBAN               string
	BIC                string
	ZeroTaxCategory    string
	TaxExemptionReason string
	Language           string
	EventName          string
	QuoteIntroDE       string
	QuoteOutroDE       string
	QuoteIntroEN       string
	QuoteOutroEN       string
	InvoiceIntroDE     string
	InvoiceOutroDE     string
	InvoiceIntroEN     string
	InvoiceOutroEN     string
}

type labels struct {
	invoice         string
	quote           string
	issueDate       string
	dueDate         string
	from            string
	billTo          string
	untagged        string
	staffSection    string
	materialSection string
	description     string
	qty             string
	days            string
	unit            string
	dayTotal        string
	hours           string
	amount          string
	subtotal        string
	tax             string
	total           string
	vatID           string
	email           string
	phone           string
	paymentTitle    string
	accountHolder   string
}

func pdfLabels(lang string) labels {
	if strings.EqualFold(strings.TrimSpace(lang), "en") {
		return labels{
			invoice:         "INVOICE",
			quote:           "QUOTE",
			issueDate:       "Issue date: ",
			dueDate:         "Due date: ",
			from:            "FROM",
			billTo:          "BILL TO",
			untagged:        "Untagged",
			staffSection:    "STAFF",
			materialSection: "EQUIPMENT",
			description:     "DESCRIPTION",
			qty:             "QTY",
			days:            "DAYS",
			unit:            "UNIT",
			dayTotal:        "DAY TOTAL",
			hours:           "HOURS",
			amount:          "AMOUNT",
			subtotal:        "Subtotal",
			tax:             "Tax",
			total:           "Total",
			vatID:           "VAT ID: ",
			email:           "Email: ",
			phone:           "Phone: ",
			paymentTitle:    "Payment details",
			accountHolder:   "Account holder: ",
		}
	}
	return labels{
		invoice:         "RECHNUNG",
		quote:           "ANGEBOT",
		issueDate:       "Rechnungsdatum: ",
		dueDate:         "Fälligkeitsdatum: ",
		from:            "ABSENDER",
		billTo:          "RECHNUNGSEMPFÄNGER",
		untagged:        "Ohne Tag",
		staffSection:    "MITARBEITER",
		materialSection: "MATERIAL",
		description:     "BESCHREIBUNG",
		qty:             "MENGE",
		days:            "TAGE",
		unit:            "EINZEL",
		dayTotal:        "PRO TAG",
		hours:           "STUNDEN",
		amount:          "BETRAG",
		subtotal:        "Zwischensumme",
		tax:             "USt.",
		total:           "Gesamtbetrag",
		vatID:           "USt-IdNr.: ",
		email:           "E-Mail: ",
		phone:           "Tel.: ",
		paymentTitle:    "Bankverbindung",
		accountHolder:   "Kontoinhaber: ",
	}
}

func Generate(doc domain.Document, seller Seller) ([]byte, error) {
	l := pdfLabels(seller.Language)
	pdf := fpdf.New("P", "mm", "A4", "")
	text := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetCompression(false)
	pdf.SetMargins(15, 15, 15)
	pdf.SetAutoPageBreak(true, 26)
	pdf.SetLineWidth(0.2)
	pdf.SetTitle(text(doc.Number), false)
	pdf.SetAuthor(text(seller.Name), false)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-22)
		pdf.SetDrawColor(210, 217, 226)
		pdf.SetLineWidth(0.2)
		pdf.Line(15, pdf.GetY(), 195, pdf.GetY())
		pdf.Ln(2)
		pdf.SetFont("Arial", "", 7)
		pdf.SetTextColor(115, 125, 139)

		y := pdf.GetY()
		var col1 []string
		if seller.Name != "" {
			col1 = append(col1, seller.Name)
		}
		if seller.Street != "" {
			col1 = append(col1, seller.Street)
		}
		if loc := strings.TrimSpace(seller.PostalCode + " " + seller.City); loc != "" {
			col1 = append(col1, loc)
		}
		pdf.SetXY(15, y)
		pdf.MultiCell(60, 3.5, text(strings.Join(col1, "\n")), "", "L", false)

		var col2 []string
		if seller.Email != "" {
			col2 = append(col2, l.email+seller.Email)
		}
		if seller.Phone != "" {
			col2 = append(col2, l.phone+seller.Phone)
		}
		if seller.VATID != "" {
			col2 = append(col2, l.vatID+seller.VATID)
		}
		pdf.SetXY(75, y)
		pdf.MultiCell(60, 3.5, text(strings.Join(col2, "\n")), "", "L", false)

		var col3 []string
		if doc.Kind == "invoice" && strings.TrimSpace(seller.IBAN) != "" {
			col3 = append(col3, "IBAN: "+strings.TrimSpace(seller.IBAN))
			if strings.TrimSpace(seller.BIC) != "" {
				col3 = append(col3, "BIC: "+strings.TrimSpace(seller.BIC))
			}
		}
		pdf.SetXY(135, y)
		pdf.MultiCell(60, 3.5, text(strings.Join(col3, "\n")), "", "L", false)
	})
	pdf.AddPage()

	title := l.invoice
	issueLabel := l.issueDate
	dueLabel := l.dueDate
	if doc.Kind == "quote" {
		title = l.quote
		if strings.EqualFold(strings.TrimSpace(seller.Language), "en") {
			issueLabel = "Quote date: "
			dueLabel = "Valid until: "
		} else {
			issueLabel = "Angebotsdatum: "
			dueLabel = "Gültig bis: "
		}
	}
	pdf.SetTextColor(29, 43, 62)
	pdf.SetFont("Arial", "B", 21)
	pdf.CellFormat(112, 11, text(title), "", 0, "L", false, 0, "")
	pdf.SetFont("Arial", "B", 10)
	pdf.SetTextColor(79, 104, 173)
	pdf.CellFormat(68, 11, text(doc.Number), "", 1, "R", false, 0, "")

	pdf.SetTextColor(105, 117, 132)
	pdf.SetFont("Arial", "", 9)
	pdf.CellFormat(90, 6, text(issueLabel+doc.IssueDate), "", 0, "L", false, 0, "")
	dueDate := "—"
	if doc.DueDate != "" {
		dueDate = doc.DueDate
	}
	pdf.CellFormat(90, 6, text(dueLabel+dueDate), "", 1, "R", false, 0, "")

	// DIN 5008 window envelope address block (Form B)
	var returnParts []string
	if seller.Name != "" {
		returnParts = append(returnParts, seller.Name)
	}
	if seller.Street != "" {
		returnParts = append(returnParts, seller.Street)
	}
	if loc := strings.TrimSpace(seller.PostalCode + " " + seller.City); loc != "" {
		returnParts = append(returnParts, loc)
	}
	pdf.SetXY(20, 45)
	pdf.SetFont("Arial", "U", 6.5)
	pdf.SetTextColor(115, 125, 139)
	pdf.CellFormat(85, 4, text(strings.Join(returnParts, " · ")), "", 1, "L", false, 0, "")

	pdf.SetXY(20, 51)
	pdf.SetFont("Arial", "B", 10)
	pdf.SetTextColor(41, 54, 72)
	pdf.MultiCell(85, 5, text(doc.CustomerName), "", "L", false)
	pdf.SetFont("Arial", "", 9.5)
	pdf.SetTextColor(62, 74, 91)
	customerAddress := address(doc.Street, doc.PostalCode, doc.City, doc.CountryCode)
	if doc.CustomerEmail != "" {
		customerAddress += "\n" + doc.CustomerEmail
	}
	pdf.SetX(20)
	pdf.MultiCell(85, 5, text(customerAddress), "", "L", false)
	nextY := pdf.GetY()
	if nextY < 85 {
		nextY = 85
	}
	pdf.SetY(nextY)
	pdf.Ln(6)
	isEN := strings.EqualFold(strings.TrimSpace(seller.Language), "en")
	eventTitle := strings.TrimSpace(seller.EventName)
	salutation := "Sehr geehrte Damen und Herren,"
	if isEN {
		salutation = "Dear Sir or Madam,"
	}
	if doc.Kind == "quote" {
		subject := "Angebot " + doc.Number
		bodyText := strings.TrimSpace(seller.QuoteIntroDE)
		if bodyText == "" {
			bodyText = "vielen Dank für Ihre Anfrage. Für Ihre Veranstaltung biete ich Ihnen wie folgt an:"
		}
		if isEN {
			subject = "Quote " + doc.Number
			bodyText = strings.TrimSpace(seller.QuoteIntroEN)
			if bodyText == "" {
				bodyText = "thank you for your inquiry. For your event, we are pleased to offer the following:"
			}
		}
		if eventTitle != "" {
			if isEN {
				subject = "Quote: " + eventTitle
			} else {
				subject = "Angebot: " + eventTitle
			}
		}
		pdf.SetFont("Arial", "B", 10)
		pdf.SetTextColor(29, 43, 62)
		pdf.CellFormat(180, 6, text(subject), "", 1, "L", false, 0, "")
		pdf.Ln(1)
		pdf.SetFont("Arial", "", 9.5)
		pdf.SetTextColor(62, 74, 91)
		pdf.MultiCell(180, 5, text(salutation+"\n"+bodyText), "", "L", false)
		pdf.Ln(4)
	} else {
		subject := "Rechnung " + doc.Number
		bodyText := strings.TrimSpace(seller.InvoiceIntroDE)
		if bodyText == "" {
			bodyText = "für die erbrachten Leistungen berechnen wir Ihnen wie folgt:"
		}
		if isEN {
			subject = "Invoice " + doc.Number
			bodyText = strings.TrimSpace(seller.InvoiceIntroEN)
			if bodyText == "" {
				bodyText = "please find below our invoice for the services provided:"
			}
		}
		if eventTitle != "" {
			if isEN {
				subject = "Invoice: " + eventTitle
			} else {
				subject = "Rechnung: " + eventTitle
			}
		}
		pdf.SetFont("Arial", "B", 10)
		pdf.SetTextColor(29, 43, 62)
		pdf.CellFormat(180, 6, text(subject), "", 1, "L", false, 0, "")
		pdf.Ln(1)
		pdf.SetFont("Arial", "", 9.5)
		pdf.SetTextColor(62, 74, 91)
		pdf.MultiCell(180, 5, text(salutation+"\n"+bodyText), "", "L", false)
		pdf.Ln(3)
	}

	materialLines, staffLines := splitDocumentLines(doc.Lines)
	cur := text(doc.Currency)

	if len(materialLines) > 0 {
		w := computeColumnWidths(pdf, l, materialLines, cur, text)
		drawTableHeader(pdf, l, w, cur, text)

		groups := make(map[string][]domain.DocumentLine)
		for _, line := range materialLines {
			tag := strings.TrimSpace(line.Tag)
			if tag == "" {
				tag = l.untagged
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
				drawTableHeader(pdf, l, w, cur, text)
			}
			groupY := pdf.GetY()
			pdf.SetFont("Arial", "B", 9)
			pdf.SetTextColor(68, 83, 106)
			pdf.SetFillColor(242, 245, 249)
			pdf.SetDrawColor(203, 213, 225)
			pdf.SetLineWidth(0.2)
			pdf.Rect(15, groupY, 180, 7, "F")
			pdf.Line(15, groupY, 195, groupY)
			pdf.Line(15, groupY+7, 195, groupY+7)
			pdf.SetXY(17, groupY)
			pdf.CellFormat(176, 7, text(tag), "", 1, "L", false, 0, "")
			pdf.SetY(groupY + 7)

			for _, line := range groups[tag] {
				cleanDesc, units, days := parseLineUnitsAndDays(line.Description, line.Quantity)
				unitCents := singleUnitPrice(line, units, days)
				dayTotalCents := dailyTotalPrice(line, unitCents, units)
				description := text(cleanDesc)
				descriptionLines := pdf.SplitText(cleanDesc, w.desc-4)
				rowHeight := float64(len(descriptionLines))*5 + 2
				if rowHeight < 8 {
					rowHeight = 8
				}
				if pdf.GetY()+rowHeight > 280 {
					pdf.AddPage()
					drawTableHeader(pdf, l, w, cur, text)
				}
				x, y := 15.0, pdf.GetY()
				pdf.SetDrawColor(226, 232, 240)
				pdf.SetLineWidth(0.2)
				pdf.SetFont("Arial", "", 9)
				pdf.SetTextColor(62, 74, 91)

				pdf.SetXY(x+2, y+1)
				pdf.MultiCell(w.desc-4, 5, description, "", "L", false)

				pdf.SetXY(x+w.desc, y)
				pdf.CellFormat(w.unit, rowHeight, formatMoney(unitCents, cur), "", 0, "R", false, 0, "")
				pdf.CellFormat(w.qty, rowHeight, text(units), "", 0, "C", false, 0, "")
				pdf.CellFormat(w.dayTotal, rowHeight, formatMoney(dayTotalCents, cur), "", 0, "R", false, 0, "")
				pdf.CellFormat(w.days, rowHeight, text(days), "", 0, "C", false, 0, "")
				pdf.CellFormat(w.amount, rowHeight, formatMoney(line.NetCents, cur), "", 1, "R", false, 0, "")

				pdf.Line(x, y+rowHeight, x+180, y+rowHeight)
				pdf.SetY(y + rowHeight)
			}
		}
	}

	if len(staffLines) > 0 {
		if len(materialLines) > 0 {
			pdf.Ln(6)
		}
		sw := computeStaffColumnWidths(pdf, l, staffLines, cur, text)
		drawStaffTableHeader(pdf, l, sw, cur, text)

		for _, line := range staffLines {
			cleanDesc, hours := parseStaffLine(line.Description, line.Quantity)
			rateCents := line.UnitCents
			if rateCents == 0 && line.Quantity > 0 && line.NetCents > 0 {
				rateCents = line.NetCents / int64(line.Quantity)
			}
			description := text(cleanDesc)
			descriptionLines := pdf.SplitText(cleanDesc, sw.desc-4)
			rowHeight := float64(len(descriptionLines))*5 + 2
			if rowHeight < 8 {
				rowHeight = 8
			}
			if pdf.GetY()+rowHeight > 280 {
				pdf.AddPage()
				drawStaffTableHeader(pdf, l, sw, cur, text)
			}
			x, y := 15.0, pdf.GetY()
			pdf.SetDrawColor(226, 232, 240)
			pdf.SetLineWidth(0.2)
			pdf.SetFont("Arial", "", 9)
			pdf.SetTextColor(62, 74, 91)

			pdf.SetXY(x+2, y+1)
			pdf.MultiCell(sw.desc-4, 5, description, "", "L", false)

			pdf.SetXY(x+sw.desc, y)
			pdf.CellFormat(sw.rate, rowHeight, formatMoney(rateCents, cur), "", 0, "R", false, 0, "")
			pdf.CellFormat(sw.hours, rowHeight, text(hours), "", 0, "C", false, 0, "")
			pdf.CellFormat(sw.amount, rowHeight, formatMoney(line.NetCents, cur), "", 1, "R", false, 0, "")

			pdf.Line(x, y+rowHeight, x+180, y+rowHeight)
			pdf.SetY(y + rowHeight)
		}
	}

	if pdf.GetY()+45 > 280 {
		pdf.AddPage()
	}
	pdf.Ln(5)
	drawTotal(pdf, text(l.subtotal), doc.NetCents, cur, false)
	taxLabel := formatTaxLabel(l.tax, doc, seller.ZeroTaxCategory)
	drawTotal(pdf, text(taxLabel), doc.TaxCents, cur, false)
	drawTotal(pdf, text(l.total), doc.GrossCents, cur, true)

	if doc.TaxCents == 0 {
		if note := zeroTaxNote(seller.ZeroTaxCategory, seller.TaxExemptionReason, seller.Language); note != "" {
			pdf.Ln(4)
			pdf.SetFont("Arial", "I", 8.5)
			pdf.SetTextColor(100, 112, 127)
			pdf.MultiCell(180, 4.5, text(note), "", "L", false)
		}
	}

	if doc.Kind == "quote" {
		outro := strings.TrimSpace(seller.QuoteOutroDE)
		if outro == "" {
			outro = "Wir freuen uns auf Ihren Auftrag und sichern Ihnen eine motivierte, pünktliche und sorgfältige Durchführung zu. Sollte dieses Angebot Ihren Vorstellungen entsprechen, senden Sie uns als Auftrag bitte dieses Angebot unterschrieben per Post oder E-Mail zurück."
		}
		if isEN {
			outro = strings.TrimSpace(seller.QuoteOutroEN)
			if outro == "" {
				outro = "We look forward to your reply. Please do not hesitate to contact us if you have any questions."
			}
		}
		if outro != "" {
			pdf.Ln(6)
			pdf.SetFont("Arial", "", 9.5)
			pdf.SetTextColor(62, 74, 91)
			pdf.MultiCell(180, 5, text(outro), "", "L", false)
		}
		pdf.Ln(10)
		pdf.SetFont("Arial", "B", 9)
		pdf.SetTextColor(75, 88, 106)
		acceptTitle := "Annahme des Angebots"
		sigLine := "Datum: ______________________      Unterschrift Kunde: __________________________________"
		if isEN {
			acceptTitle = "Acceptance of quote"
			sigLine = "Date: ______________________      Customer signature: __________________________________"
		}
		pdf.CellFormat(180, 6, text(acceptTitle), "", 1, "L", false, 0, "")
		pdf.Ln(6)
		pdf.SetFont("Arial", "", 9)
		pdf.SetTextColor(62, 74, 91)
		pdf.CellFormat(180, 8, text(sigLine), "", 1, "L", false, 0, "")
	} else if doc.Kind == "invoice" {
		outro := strings.TrimSpace(seller.InvoiceOutroDE)
		if isEN {
			outro = strings.TrimSpace(seller.InvoiceOutroEN)
		}
		if outro != "" {
			pdf.Ln(6)
			pdf.SetFont("Arial", "", 9.5)
			pdf.SetTextColor(62, 74, 91)
			pdf.MultiCell(180, 5, text(outro), "", "L", false)
		}
		if strings.TrimSpace(seller.IBAN) != "" {
			pdf.Ln(6)
			pdf.SetFont("Arial", "B", 9)
			pdf.SetTextColor(75, 88, 106)
			pdf.CellFormat(180, 6, text(l.paymentTitle), "", 1, "L", false, 0, "")
			pdf.SetFont("Arial", "", 9)
			pdf.SetTextColor(100, 112, 127)
			var payLines []string
			if seller.Name != "" {
				payLines = append(payLines, l.accountHolder+seller.Name)
			}
			payLines = append(payLines, "IBAN: "+strings.TrimSpace(seller.IBAN))
			if strings.TrimSpace(seller.BIC) != "" {
				payLines = append(payLines, "BIC: "+strings.TrimSpace(seller.BIC))
			}
			pdf.MultiCell(180, 5, text(strings.Join(payLines, "\n")), "", "L", false)
		}
	}

	var output bytes.Buffer
	if err := pdf.Output(&output); err != nil {
		return nil, fmt.Errorf("render PDF: %w", err)
	}
	return output.Bytes(), nil
}

var (
	lineUnitsDaysRe = regexp.MustCompile(`\s*·\s*(\d+)\s+units?\s*×\s*(\d+)\s+days?\s*$`)
	lineHoursRe     = regexp.MustCompile(`\s*·\s*(\d+)\s+hours?\s*$`)
)

func splitDocumentLines(lines []domain.DocumentLine) (materials, staff []domain.DocumentLine) {
	for _, line := range lines {
		tag := strings.ToLower(strings.TrimSpace(line.Tag))
		switch tag {
		case "staff", "mitarbeiter", "crew", "personal":
			staff = append(staff, line)
			continue
		}
		if lineHoursRe.MatchString(line.Description) {
			staff = append(staff, line)
			continue
		}
		materials = append(materials, line)
	}
	return materials, staff
}

func parseStaffLine(description string, qty int) (cleanDesc, hours string) {
	if m := lineHoursRe.FindStringSubmatchIndex(description); m != nil {
		cleanDesc = strings.TrimSpace(description[:m[0]])
		hours = description[m[2]:m[3]]
		return cleanDesc, hours
	}
	return description, fmt.Sprint(qty)
}

func parseLineUnitsAndDays(description string, qty int) (cleanDesc, units, days string) {
	if m := lineUnitsDaysRe.FindStringSubmatchIndex(description); m != nil {
		cleanDesc = strings.TrimSpace(description[:m[0]])
		units = description[m[2]:m[3]]
		days = description[m[4]:m[5]]
		return cleanDesc, units, days
	}
	return description, fmt.Sprint(qty), "—"
}

func singleUnitPrice(line domain.DocumentLine, unitsStr, daysStr string) int64 {
	u, uErr := strconv.ParseInt(unitsStr, 10, 64)
	d, dErr := strconv.ParseInt(daysStr, 10, 64)
	if uErr == nil && dErr == nil && u > 0 && d > 0 && line.NetCents > 0 {
		return line.NetCents / (u * d)
	}
	if line.Quantity > 0 && line.NetCents > 0 {
		return line.NetCents / int64(line.Quantity)
	}
	return line.UnitCents
}

func dailyTotalPrice(line domain.DocumentLine, unitCents int64, unitsStr string) int64 {
	u, err := strconv.ParseInt(unitsStr, 10, 64)
	if err == nil && u > 0 {
		return unitCents * u
	}
	if line.Quantity > 0 {
		return unitCents * int64(line.Quantity)
	}
	return unitCents
}

type columnWidths struct {
	desc     float64
	unit     float64
	qty      float64
	dayTotal float64
	days     float64
	amount   float64
}

func computeColumnWidths(pdf *fpdf.Fpdf, l labels, lines []domain.DocumentLine, cur string, text func(string) string) columnWidths {
	const totalWidth = 180.0
	const pad = 3.0

	pdf.SetFont("Arial", "B", 7.5)
	w := columnWidths{
		unit:     pdf.GetStringWidth(text(l.unit)+" ("+cur+")") + pad,
		qty:      14.0,
		dayTotal: pdf.GetStringWidth(text(l.dayTotal)+" ("+cur+")") + pad,
		days:     14.0,
		amount:   pdf.GetStringWidth(text(l.amount)+" ("+cur+")") + pad,
	}

	pdf.SetFont("Arial", "", 9)
	for _, line := range lines {
		_, units, days := parseLineUnitsAndDays(line.Description, line.Quantity)
		unitCents := singleUnitPrice(line, units, days)
		dayTotalCents := dailyTotalPrice(line, unitCents, units)
		if v := pdf.GetStringWidth(formatMoney(unitCents, cur)) + pad; v > w.unit {
			w.unit = v
		}
		if v := pdf.GetStringWidth(formatMoney(dayTotalCents, cur)) + pad; v > w.dayTotal {
			w.dayTotal = v
		}
		if v := pdf.GetStringWidth(formatMoney(line.NetCents, cur)) + pad; v > w.amount {
			w.amount = v
		}
	}

	if w.dayTotal > w.unit {
		w.unit = w.dayTotal
	} else {
		w.dayTotal = w.unit
	}
	w.desc = totalWidth - (w.unit + w.qty + w.dayTotal + w.days + w.amount)
	if w.desc < 40 {
		w.desc = 40
	}
	return w
}

type staffColumnWidths struct {
	desc   float64
	rate   float64
	hours  float64
	amount float64
}

func computeStaffColumnWidths(pdf *fpdf.Fpdf, l labels, lines []domain.DocumentLine, cur string, text func(string) string) staffColumnWidths {
	const totalWidth = 180.0
	const pad = 4.0

	pdf.SetFont("Arial", "B", 7.5)
	w := staffColumnWidths{
		rate:   pdf.GetStringWidth(text(l.unit)+" ("+cur+")") + pad,
		hours:  pdf.GetStringWidth(text(l.hours)) + pad,
		amount: pdf.GetStringWidth(text(l.amount)+" ("+cur+")") + pad,
	}

	pdf.SetFont("Arial", "", 9)
	for _, line := range lines {
		rateCents := line.UnitCents
		if rateCents == 0 && line.Quantity > 0 && line.NetCents > 0 {
			rateCents = line.NetCents / int64(line.Quantity)
		}
		if v := pdf.GetStringWidth(formatMoney(rateCents, cur)) + pad; v > w.rate {
			w.rate = v
		}
		if v := pdf.GetStringWidth(formatMoney(line.NetCents, cur)) + pad; v > w.amount {
			w.amount = v
		}
	}

	w.desc = totalWidth - (w.rate + w.hours + w.amount)
	if w.desc < 60 {
		w.desc = 60
	}
	return w
}

func drawSectionHeading(pdf *fpdf.Fpdf, title string, text func(string) string) {
	y := pdf.GetY() + 3
	pdf.SetFont("Arial", "B", 10)
	pdf.SetTextColor(29, 43, 62)
	pdf.SetXY(15, y)
	pdf.CellFormat(180, 6, text(title), "", 1, "L", false, 0, "")
	pdf.SetY(pdf.GetY() + 1)
}

func drawTableHeader(pdf *fpdf.Fpdf, l labels, w columnWidths, currency string, text func(string) string) {
	drawSectionHeading(pdf, l.materialSection, text)

	y := pdf.GetY()
	pdf.SetFont("Arial", "B", 7.5)
	pdf.SetTextColor(91, 104, 122)
	pdf.SetFillColor(248, 249, 251)
	pdf.SetDrawColor(148, 163, 184)
	pdf.SetLineWidth(0.25)

	pdf.Rect(15, y, 180, 8, "F")
	pdf.Line(15, y, 195, y)
	pdf.Line(15, y+8, 195, y+8)

	pdf.SetXY(15, y)
	pdf.CellFormat(w.desc, 8, text(l.description), "", 0, "L", false, 0, "")
	pdf.CellFormat(w.unit, 8, text(l.unit)+" ("+currency+")", "", 0, "R", false, 0, "")
	pdf.CellFormat(w.qty, 8, text(l.qty), "", 0, "C", false, 0, "")
	pdf.CellFormat(w.dayTotal, 8, text(l.dayTotal)+" ("+currency+")", "", 0, "R", false, 0, "")
	pdf.CellFormat(w.days, 8, text(l.days), "", 0, "C", false, 0, "")
	pdf.CellFormat(w.amount, 8, text(l.amount)+" ("+currency+")", "", 1, "R", false, 0, "")
	pdf.SetY(y + 8)
}

func drawStaffTableHeader(pdf *fpdf.Fpdf, l labels, w staffColumnWidths, currency string, text func(string) string) {
	y := pdf.GetY() + 3
	pdf.SetFont("Arial", "B", 10)
	pdf.SetTextColor(29, 43, 62)
	pdf.SetXY(15, y)
	pdf.CellFormat(180, 6, text(l.staffSection), "", 1, "L", false, 0, "")

	y = pdf.GetY() + 1
	pdf.SetFont("Arial", "B", 7.5)
	pdf.SetTextColor(91, 104, 122)
	pdf.SetFillColor(248, 249, 251)
	pdf.SetDrawColor(148, 163, 184)
	pdf.SetLineWidth(0.25)

	pdf.Rect(15, y, 180, 8, "F")
	pdf.Line(15, y, 195, y)
	pdf.Line(15, y+8, 195, y+8)

	pdf.SetXY(15, y)
	pdf.CellFormat(w.desc, 8, text(l.description), "", 0, "L", false, 0, "")
	pdf.CellFormat(w.rate, 8, text(l.unit)+" ("+currency+")", "", 0, "R", false, 0, "")
	pdf.CellFormat(w.hours, 8, text(l.hours), "", 0, "C", false, 0, "")
	pdf.CellFormat(w.amount, 8, text(l.amount)+" ("+currency+")", "", 1, "R", false, 0, "")
	pdf.SetY(y + 8)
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

func formatTaxLabel(base string, doc domain.Document, category string) string {
	cat := strings.ToUpper(strings.TrimSpace(category))
	if doc.TaxCents == 0 {
		if cat == "" || cat == "NONE" {
			return fmt.Sprintf("%s (0%%)", base)
		}
		return fmt.Sprintf("%s (0%%, %s)", base, cat)
	}
	seen := make(map[int]bool)
	rates := make([]int, 0, len(doc.Lines))
	for _, line := range doc.Lines {
		if !seen[line.TaxRateBPS] {
			seen[line.TaxRateBPS] = true
			rates = append(rates, line.TaxRateBPS)
		}
	}
	sort.Ints(rates)
	if len(rates) == 1 {
		bps := rates[0]
		if bps%100 == 0 {
			return fmt.Sprintf("%s (%d%%)", base, bps/100)
		}
		return fmt.Sprintf("%s (%d.%02d%%)", base, bps/100, bps%100)
	}
	return base
}

func zeroTaxNote(category, customReason, lang string) string {
	if r := strings.TrimSpace(customReason); r != "" {
		return r
	}
	isEN := strings.EqualFold(strings.TrimSpace(lang), "en")
	switch strings.ToUpper(strings.TrimSpace(category)) {
	case "E":
		if isEN {
			return "Exempt from VAT (tax code E)."
		}
		return "Steuerbefreit (Steuerkategorie E)."
	case "AE":
		if isEN {
			return "VAT reverse charge (tax code AE)."
		}
		return "Steuerschuldnerschaft des Leistungsempfängers / Reverse Charge (Steuerkategorie AE)."
	case "K":
		if isEN {
			return "Intra-Community supply – no VAT charged (tax code K)."
		}
		return "Innergemeinschaftliche Lieferung – keine USt. (Steuerkategorie K)."
	case "Z":
		if isEN {
			return "Zero-rated VAT (tax code Z)."
		}
		return "Nullsteuersatz – 0 % USt. (Steuerkategorie Z)."
	default:
		return ""
	}
}

func formatMoney(cents int64, currency string) string {
	return fmt.Sprintf("%d.%02d %s", cents/100, cents%100, currency)
}

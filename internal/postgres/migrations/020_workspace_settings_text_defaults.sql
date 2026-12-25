ALTER TABLE workspace_settings
    ALTER COLUMN quote_intro_de SET DEFAULT 'vielen Dank für Ihre Anfrage. Für Ihre Veranstaltung biete ich Ihnen wie folgt an:',
    ALTER COLUMN quote_outro_de SET DEFAULT 'Wir freuen uns auf Ihren Auftrag und sichern Ihnen eine motivierte, pünktliche und sorgfältige Durchführung zu. Sollte dieses Angebot Ihren Vorstellungen entsprechen, senden Sie uns als Auftrag bitte dieses Angebot unterschrieben per Post oder E-Mail zurück.',
    ALTER COLUMN quote_intro_en SET DEFAULT 'thank you for your inquiry. For your event, we are pleased to offer the following:',
    ALTER COLUMN quote_outro_en SET DEFAULT 'We look forward to your reply. Please do not hesitate to contact us if you have any questions.',
    ALTER COLUMN invoice_intro_de SET DEFAULT 'für die erbrachten Leistungen berechnen wir Ihnen wie folgt:',
    ALTER COLUMN invoice_outro_de SET DEFAULT 'Bitte überweisen Sie den Betrag unter Angabe der Rechnungsnummer auf das unten genannte Konto. Vielen Dank für Ihren Auftrag!',
    ALTER COLUMN invoice_intro_en SET DEFAULT 'please find below our invoice for the services provided:',
    ALTER COLUMN invoice_outro_en SET DEFAULT 'Please transfer the amount quoting the invoice number to the bank account listed below. Thank you for your business!';

UPDATE workspace_settings
SET
    quote_intro_de   = CASE WHEN quote_intro_de   = '' THEN 'vielen Dank für Ihre Anfrage. Für Ihre Veranstaltung biete ich Ihnen wie folgt an:' ELSE quote_intro_de END,
    quote_outro_de   = CASE WHEN quote_outro_de   = '' THEN 'Wir freuen uns auf Ihren Auftrag und sichern Ihnen eine motivierte, pünktliche und sorgfältige Durchführung zu. Sollte dieses Angebot Ihren Vorstellungen entsprechen, senden Sie uns als Auftrag bitte dieses Angebot unterschrieben per Post oder E-Mail zurück.' ELSE quote_outro_de END,
    quote_intro_en   = CASE WHEN quote_intro_en   = '' THEN 'thank you for your inquiry. For your event, we are pleased to offer the following:' ELSE quote_intro_en END,
    quote_outro_en   = CASE WHEN quote_outro_en   = '' THEN 'We look forward to your reply. Please do not hesitate to contact us if you have any questions.' ELSE quote_outro_en END,
    invoice_intro_de = CASE WHEN invoice_intro_de = '' THEN 'für die erbrachten Leistungen berechnen wir Ihnen wie folgt:' ELSE invoice_intro_de END,
    invoice_outro_de = CASE WHEN invoice_outro_de = '' THEN 'Bitte überweisen Sie den Betrag unter Angabe der Rechnungsnummer auf das unten genannte Konto. Vielen Dank für Ihren Auftrag!' ELSE invoice_outro_de END,
    invoice_intro_en = CASE WHEN invoice_intro_en = '' THEN 'please find below our invoice for the services provided:' ELSE invoice_intro_en END,
    invoice_outro_en = CASE WHEN invoice_outro_en = '' THEN 'Please transfer the amount quoting the invoice number to the bank account listed below. Thank you for your business!' ELSE invoice_outro_en END;

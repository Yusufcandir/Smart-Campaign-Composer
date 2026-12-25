-- Modelin kitle seçiminde kullanmadığını bildirdiği istekler. Kuraldan veya metinden yeniden
-- hesaplanamaz, saklanmazsa sayfa yenilenince kaybolur. Eski satırlarda boştur.
ALTER TABLE campaign_versions ADD COLUMN segment_warnings text[] NOT NULL DEFAULT '{}';

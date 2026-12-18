-- Demo admin oturumunun bağlandığı varsayılan işletme. Seed çalışmasa da panel kullanılabilsin.
INSERT INTO operators (id, name)
VALUES ('6f1c2a7e-3b0d-4c55-9a51-2f6c0d1e9a01', 'Fethiye Demo Tekne İşletmesi')
ON CONFLICT (id) DO NOTHING;

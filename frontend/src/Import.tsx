import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { Download, Upload } from "lucide-react";
import { api, dateLabel, type Boat } from "./shared";
import "./import.css";

type Props = { boats: Boat[]; boatId: string; setBoatId: (id: string) => void };
type Summary = {
  rows: number;
  inserted: number;
  skipped_existing: number;
  date_from: string;
  date_to: string;
  synthetic: boolean;
  campaigns: string[];
  has_costs: boolean;
  dry_run: boolean;
};
const maxBytes = 2 * 1024 * 1024;
const number = new Intl.NumberFormat("tr-TR");
const columns: [string, boolean, string][] = [
  [
    "Tarih",
    true,
    "2025-06-14 veya 14.06.2025. Yalnız geçmiş günler; teknede günde tek tur.",
  ],
  ["Tekne_Kapasitesi", true, "O günkü koltuk sayısı (1–500)."],
  ["Satilan_Bilet", true, "Satılan bilet; kapasiteyi aşamaz."],
  ["Bilet_Fiyati_TL", true, "Kişi başı fiyat, ör. 1200 veya 1050,50."],
  ["Kampanya", false, 'Kampanya adı; boş veya "Yok" kampanyasız.'],
  ["Kampanya_Indirim_Yuzde", false, "0–100."],
  [
    "Hava_Kategorisi",
    false,
    "Güneşli, Parçalı bulutlu, Bulutlu, Rüzgarlı, Yağmurlu.",
  ],
  [
    "Resmi_Tatil",
    false,
    "Evet / Hayır. Kolon yoksa resmi tatil takviminden bulunur.",
  ],
  [
    "Yakit_Gideri_TL, Yemek_Gideri_TL, Personel_Gideri_TL, Diger_Gider_TL",
    false,
    "Tur giderleri (TL). Dördü birlikte verilirse kâr hesaplanır.",
  ],
  [
    "Veri_Turu",
    false,
    '"SENTETİK" veya "SENTETIK" içeriyorsa kayıtlar sentetik etiketlenir.',
  ],
];

function SummaryList({ s }: { s: Summary }) {
  const range =
    s.date_from === s.date_to
      ? dateLabel(s.date_from)
      : dateLabel(s.date_from) + " – " + dateLabel(s.date_to);
  return (
    <dl className="imp-summary">
      <div>
        <dt>Satır</dt>
        <dd>{number.format(s.rows)}</dd>
      </div>
      <div>
        <dt>Tarih aralığı</dt>
        <dd>{range}</dd>
      </div>
      <div>
        <dt>{s.dry_run ? "Eklenecek tur" : "Eklenen tur"}</dt>
        <dd className={s.inserted ? "imp-good" : ""}>
          {number.format(s.inserted)}
        </dd>
      </div>
      <div>
        <dt>Zaten var (atlanır)</dt>
        <dd>{number.format(s.skipped_existing)}</dd>
      </div>
      <div>
        <dt>Kampanyalar</dt>
        <dd>{s.campaigns.length ? s.campaigns.join(", ") : "Yok"}</dd>
      </div>
      <div>
        <dt>Giderler</dt>
        <dd>
          {s.has_costs
            ? "Var — kâr hesaplanır"
            : 'Yok — kâr "Gider girilmedi" görünür'}
        </dd>
      </div>
      <div>
        <dt>Veri türü</dt>
        <dd>
          {s.synthetic ? (
            <span className="imp-tag">Sentetik</span>
          ) : (
            "Gerçek kayıt"
          )}
        </dd>
      </div>
    </dl>
  );
}

export function Import({ boats, boatId, setBoatId }: Props) {
  const [boat, setBoat] = useState(
    boats.find((b) => b.id === boatId)?.id ?? boats[0]?.id ?? "",
  );
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<Summary>();
  const [result, setResult] = useState<Summary>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  function reset() {
    setPreview(undefined);
    setResult(undefined);
    setError("");
  }
  function check(f: File | null) {
    if (!f) return "";
    if (!f.name.toLowerCase().endsWith(".csv"))
      return 'Yalnız .csv dosyası yüklenebilir. Excel’de "CSV UTF-8" olarak kaydedin.';
    if (f.size > maxBytes) return "Dosya en fazla 2 MB olabilir.";
    return "";
  }
  async function send(dryRun: boolean) {
    if (busy || !file || !boat || (!dryRun && !preview?.inserted)) return;
    const problem = check(file);
    if (problem) return setError(problem);
    setBusy(true);
    setError("");
    if (dryRun) {
      setPreview(undefined);
      setResult(undefined);
    }
    const form = new FormData();
    form.append("file", file);
    try {
      const s = await api<Summary>(
        `/admin/boats/${boat}/import?dry_run=${dryRun}`,
        form,
        "POST",
      );
      if (dryRun) setPreview(s);
      else {
        setResult(s);
        setPreview(undefined);
        setBoatId(boat);
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  function submit(e: FormEvent) {
    e.preventDefault();
    void send(true);
  }
  const boatName = boats.find((b) => b.id === boat)?.name;

  return (
    <div className="stack imp">
      <div className="page-head">
        <div>
          <h1>Veri yükle</h1>
          <p className="muted">
            Geçmiş tur kayıtlarınızı Excel’den CSV olarak yükleyin. Önce
            önizleyin; zaten kayıtlı günler değiştirilmez, atlanır.
          </p>
        </div>
        <a className="button" href="/api/v1/admin/import/template.csv" download>
          <Download aria-hidden="true" />
          Şablonu indir
        </a>
      </div>

      {!boats.length ? (
        <section className="panel">
          <p>
            Veri yüklemek için önce{" "}
            <Link to="/admin/boats">bir tekne ekleyin</Link>.
          </p>
        </section>
      ) : (
        <form className="panel imp-form" onSubmit={submit}>
          <label>
            Tekne
            <select
              value={boat}
              disabled={busy}
              onChange={(e) => {
                setBoat(e.target.value);
                reset();
              }}
            >
              {boats.map((b) => (
                <option key={b.id} value={b.id}>
                  {b.name}
                </option>
              ))}
            </select>
          </label>
          <label>
            CSV dosyası
            <input
              type="file"
              accept=".csv,text/csv"
              required
              disabled={busy}
              onChange={(e) => {
                const f = e.target.files?.[0] ?? null;
                setFile(f);
                reset();
                setError(check(f));
              }}
            />
            <small className="muted">
              En fazla 2 MB ve 5.000 satır · virgül veya noktalı virgül ayraçlı
            </small>
          </label>
          <div className="row imp-actions">
            <button disabled={busy || !file}>
              {busy && !preview ? "Okunuyor…" : "Önizle"}
            </button>
            {preview && (
              <button
                type="button"
                className="primary"
                disabled={busy || preview.inserted === 0}
                onClick={() => void send(false)}
              >
                <Upload aria-hidden="true" />
                {busy
                  ? "İçe aktarılıyor…"
                  : `İçe aktar (${number.format(preview.inserted)} tur)`}
              </button>
            )}
          </div>
          {error && (
            <div role="alert" className="error imp-wide">
              {error}
            </div>
          )}
        </form>
      )}

      {preview && (
        <section className="panel stack" aria-live="polite">
          <h2>Önizleme · {boatName}</h2>
          <SummaryList s={preview} />
          {preview.inserted === 0 ? (
            <p className="muted">
              Bu dosyadaki tüm günler teknede zaten kayıtlı; eklenecek tur yok.
            </p>
          ) : (
            <p className="muted">
              Henüz hiçbir şey kaydedilmedi. Doğruysa “İçe aktar”a basın.
            </p>
          )}
        </section>
      )}

      {result && (
        <section className="panel stack" role="status">
          <h2 className="imp-good">İçe aktarma tamamlandı · {boatName}</h2>
          <SummaryList s={result} />
          <p>
            <Link to="/admin">Genel bakışa git →</Link>{" "}
            <span className="muted">
              Yeni turları görmek için tarih aralığını{" "}
              {dateLabel(result.date_from)} – {dateLabel(result.date_to)} olarak
              seçin.
            </span>
          </p>
        </section>
      )}

      <section className="panel stack">
        <h2>Kolonlar</h2>
        <p className="muted">
          İlk satır başlık olmalı; kolon sırası önemsiz, tanınmayan kolonlar yok
          sayılır. Excel’de “Farklı kaydet → CSV UTF-8 (virgülle ayrılmış)” ya
          da “CSV (noktalı virgülle ayrılmış)” seçin. Noktalı virgüllü dosyada
          tutarlar 1050,50 biçiminde yazılabilir.
        </p>
        <div className="table-wrap">
          <table className="imp-columns">
            <thead>
              <tr>
                <th>Kolon</th>
                <th>Durum</th>
                <th>Açıklama</th>
              </tr>
            </thead>
            <tbody>
              {columns.map(([name, required, note]) => (
                <tr key={name}>
                  <td>
                    <code>{name}</code>
                  </td>
                  <td>{required ? "Zorunlu" : "İsteğe bağlı"}</td>
                  <td>{note}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}

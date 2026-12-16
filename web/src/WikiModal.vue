<script setup lang="ts">
import { BookOpen, Coins, Compass, Flame, Handshake, Sparkles, Swords, X } from "@lucide/vue";
import { onMounted, onUnmounted, ref } from "vue";

const emit = defineEmits<{ close: [] }>();

const sections = [
  { id: "start", label: "Старт и день", icon: Compass },
  { id: "economy", label: "Экономика", icon: Coins },
  { id: "crisis", label: "Голод и руины", icon: Flame },
  { id: "tech", label: "Фокусы", icon: Sparkles },
  { id: "war", label: "Армия и война", icon: Swords },
  { id: "diplomacy", label: "Команда и торговля", icon: Handshake },
] as const;

type SectionId = (typeof sections)[number]["id"];
const active = ref<SectionId>("start");
const body = ref<HTMLElement>();

function select(id: SectionId) {
  active.value = id;
  body.value?.scrollTo({ top: 0 });
}

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") emit("close");
}

onMounted(() => window.addEventListener("keydown", onKey));
onUnmounted(() => window.removeEventListener("keydown", onKey));
</script>

<template>
  <div
    class="wiki-backdrop"
    role="dialog"
    aria-modal="true"
    aria-label="Вики по игре Гегемония"
    @click.self="emit('close')"
    @keydown.esc="emit('close')"
  >
    <article class="wiki-shell">
      <header class="wiki-head">
        <div class="wiki-title">
          <BookOpen :size="22" />
          <div>
            <h2>Вики · Гегемония</h2>
            <p>Короткий справочник, чтобы быстро разобраться в игре</p>
          </div>
        </div>
        <button type="button" class="wiki-close" aria-label="Закрыть вики" @click="emit('close')">
          <X :size="20" />
        </button>
      </header>

      <div class="wiki-layout">
        <nav class="wiki-nav" aria-label="Разделы вики">
          <button
            v-for="s in sections"
            :key="s.id"
            type="button"
            :aria-current="active === s.id ? 'page' : undefined"
            @click="select(s.id)"
          >
            <component :is="s.icon" :size="17" />
            <span>{{ s.label }}</span>
          </button>
        </nav>

        <section ref="body" class="wiki-body">
          <template v-if="active === 'start'">
            <h3>Как устроен мир</h3>
            <p>
              Все игроки живут на одной карте из <b>560 провинций</b>. Вы можете основать собственную
              страну, присоединиться к чужой по заявке или приглашению, либо просто наблюдать за сезоном.
            </p>

            <h4>С чего начать в первый день</h4>
            <ul>
              <li>
                <b>Выберите столицу:</b> нажмите на любую свободную провинцию, задайте название, цвет и
                рисунок флага. Лучше брать равнину (бонус к фермам) или землю с ресурсом: чернозёмом,
                рудным хребтом или торговым узлом.
              </li>
              <li>
                <b>Стартовый набор:</b> 600 золота, 120 еды, 40 промышленности, 12 жителей (из 25 мест),
                2 пехотинца, счастье 80% и налог 15%.
              </li>
              <li>
                <b>Первые постройки:</b> поставьте <b>Банк</b> (200 золота) ради стабильного дохода и
                следите за едой — если планируете растить армию, заранее постройте <b>Ферму</b>.
              </li>
              <li>
                <b>Основать страну можно один раз за сезон.</b> Если страну распустить или потерять,
                можно вступить в другую.
              </li>
            </ul>

            <h4>Расписание игровых дней (МСК)</h4>
            <p>
              Приказы на стройку, найм и дипломатию отдаются в течение дня, а доходы, рост населения и
              очереди считаются по расписанию:
            </p>
            <div class="wiki-table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Время (МСК)</th>
                    <th>Что происходит</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td><b>09:00</b></td>
                    <td>Конец ночной паузы — открываются игровые команды (без начислений)</td>
                  </tr>
                  <tr>
                    <td><b>12:00, 15:00, 18:00, 21:00</b></td>
                    <td>Расчёт игрового дня: налоги, еда, стройка, найм, исследования</td>
                  </tr>
                  <tr>
                    <td><b>00:00</b></td>
                    <td>Последний расчёт за сутки и начало ночной паузы</td>
                  </tr>
                  <tr>
                    <td><b>00:00 – 09:00</b></td>
                    <td>Ночная пауза: карту и отчёты можно смотреть, команды закрыты</td>
                  </tr>
                </tbody>
              </table>
            </div>

            <h4>Мировые события и рейтинг</h4>
            <p>
              Каждые <b>8 игровых дней</b> случается мировое событие на 2 дня: <b>Засуха</b> (фермы
              −30%), <b>Бум</b> (банки и торговые маршруты +25%), <b>Зима</b> (расход техники ×2, но реки
              можно переходить по льду без мостов) или <b>Саммит</b> (нельзя объявлять новые войны).
            </p>
            <div class="wiki-tip">
              <b>Как считаются очки сезона:</b> 100 за каждую провинцию + 10 за каждого жителя + 25 за
              каждое целое здание + 50 за каждый изученный фокус.
            </div>
          </template>

          <template v-else-if="active === 'economy'">
            <h3>Здания и ресурсы</h3>
            <p>
              В каждой провинции изначально <b>4 слота</b> под застройку (с фокусом «Урбанизация» —
              <b>5 слотов</b>). Построенное здание начинает работать со следующего расчёта дня. Снос
              бесплатный, но золото не возвращается.
            </p>
            <div class="wiki-table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Здание</th>
                    <th>Цена</th>
                    <th>Что даёт за день</th>
                    <th>Содержание</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td><b>Банк</b></td>
                    <td>200 зол.</td>
                    <td>+25 золота (макс. 2 в провинции)</td>
                    <td>—</td>
                  </tr>
                  <tr>
                    <td><b>Ферма</b></td>
                    <td>300 зол.</td>
                    <td>+35 еды (до бонусов местности)</td>
                    <td>—</td>
                  </tr>
                  <tr>
                    <td><b>Завод</b></td>
                    <td>350 зол.</td>
                    <td>+20 промышленности и выпуск танков</td>
                    <td>5 зол.</td>
                  </tr>
                  <tr>
                    <td><b>Жилой квартал</b></td>
                    <td>250 зол.</td>
                    <td>+4% счастья всей стране, +15 мест здесь</td>
                    <td>—</td>
                  </tr>
                  <tr>
                    <td><b>Казарма</b></td>
                    <td>350 зол.</td>
                    <td>Выпускает до 3 пехотинцев за день из очереди</td>
                    <td>5 зол.</td>
                  </tr>
                  <tr>
                    <td><b>Порт</b></td>
                    <td>400 зол.</td>
                    <td>Морская торговля и до 2 крейсеров (1 на берег)</td>
                    <td>—</td>
                  </tr>
                  <tr>
                    <td><b>ПВО</b></td>
                    <td>450 зол.</td>
                    <td>Перехват дронов и бомб (нужна Военная III, 1 на землю)</td>
                    <td>5 пром.</td>
                  </tr>
                </tbody>
              </table>
            </div>

            <h4>Местность и природные бонусы</h4>
            <ul>
              <li><b>Равнина:</b> фермы дают <b>+15%</b> еды.</li>
              <li><b>Побережье:</b> здесь можно построить <b>Порт</b>.</li>
              <li>
                <b>Холмы:</b> защита армии <b>+25%</b>, но стройка дороже на <b>20%</b> (кроме жилых
                кварталов).
              </li>
              <li><b>Чернозём:</b> фермы дают <b>+40%</b> еды.</li>
              <li>
                <b>Рудный хребет:</b> заводы дают <b>+40%</b> промышленности, но население растёт чуть
                медленнее (−15%).
              </li>
              <li>
                <b>Торговый узел:</b> банки дают <b>+30%</b> золота и открывается
                <b>+1 торговый маршрут</b>.
              </li>
            </ul>

            <h4>Налоги, счастье и лимит земель</h4>
            <ul>
              <li>
                <b>Налог от 0% до 15%</b> не снижает счастье. От 16% до 30% счастье падает умеренно, выше
                30% — резко.
              </li>
              <li>
                <b>Счастье 60% и выше:</b> в каждой провинции с местами рождается +1 житель в день (если
                нет голода и эпидемии).
              </li>
              <li>
                <b>Низкое счастье опасно:</b> ниже <b>40%</b> жители уезжают к более счастливым соседям
                (при открытых границах), ниже <b>35%</b> фермы и заводы работают на 75%, ниже
                <b>20%</b> есть 50% шанс разрушения здания, ниже <b>10%</b> начинают отделяться окраины.
              </li>
              <li>
                <b>Закрытые границы</b> останавливают эмиграцию, но отнимают −4% счастья каждый день.
              </li>
              <li>
                <b>Лимит провинций:</b> базово <b>6</b> (+1 за активного правителя и ещё до +9 от ветки
                «Государство»). Каждая лишняя провинция сверх лимита даёт −3% к налогам и заводам
                (максимум −60%), но не режет банки.
              </li>
            </ul>
          </template>

          <template v-else-if="active === 'crisis'">
            <h3>Голод, запустение и руины</h3>
            <p>
              Каждый житель потребляет <b>0,3 еды</b> в день (округляется вверх), а каждый пехотинец —
              <b>3 еды</b>. Если к расчёту дня еды не хватило, начинается <b>голод</b>: счастье падает на
              12%, погибает 15% пехоты, а рост населения останавливается.
            </p>
            <p>
              Если <b>7 реальных суток</b> никто из участников страны не заходил в игру и не отдавал
              команд, начинается <b>запустение</b> — даже при полных складах еды. Достаточно зайти одному
              игроку, чтобы его остановить.
            </p>

            <div class="wiki-table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Дней кризиса подряд</th>
                    <th>Что происходит со страной</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td><b>1 – 3 дня</b></td>
                    <td>Обычные штрафы голода; при одном лишь запустении останавливается рост</td>
                  </tr>
                  <tr>
                    <td><b>4 – 6 дней</b></td>
                    <td>Каждая провинция теряет <b>10% населения</b> каждый игровой день</td>
                  </tr>
                  <tr>
                    <td><b>7 – 9 дней</b></td>
                    <td>Потери растут до <b>20% населения</b> + разрушается по 1 постройке за день</td>
                  </tr>
                  <tr>
                    <td><b>10+ дней</b></td>
                    <td>
                      Если жителей не осталось — страна гибнет, а столица становится <b>руинами</b>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>

            <h4>Что происходит с руинами</h4>
            <ul>
              <li>Казна погибшей страны сгорает, остальные провинции становятся нейтральными.</li>
              <li>
                На месте столицы <b>15 игровых дней</b> лежат руины с обрывком старого флага — обычная
                колонизация там запрещена.
              </li>
              <li>
                Любая соседняя страна или новый игрок может <b>восстановить город за 200 золота</b>
                (новый игрок платит из стартовых 600 и остаётся с 400). Город получает 12 жителей без
                старых построек.
              </li>
              <li>Через 15 игровых дней руины исчезают сами, и земля снова становится обычной.</li>
            </ul>

            <div class="wiki-tip">
              <b>Эпидемии:</b> страны со счастьем ниже 50% (без «Государства II») рискуют подхватить
              болезнь на 2 дня — она уносит 15% населения, −10% счастья и тормозит рост.
            </div>
          </template>

          <template v-else-if="active === 'tech'">
            <h3>Фокусы (технологии)</h3>
            <p>
              В стране одновременно идёт <b>одно исследование</b>, оно длится <b>2 игровых дня</b>.
              Внутри ветки уровни открываются строго по порядку (I → II → III → IV). Стоимость уровней:
              <b>400 / 550 / 700 / 900 золота</b>. Отменить исследование нельзя.
            </p>
            <div class="wiki-table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Ур.</th>
                    <th>Экономика</th>
                    <th>Военная доктрина</th>
                    <th>Государство</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td><b>I</b><br><small>400</small></td>
                    <td><b>Аграрная реформа:</b> фермы +15%</td>
                    <td><b>Модернизация:</b> сила пехоты +15%</td>
                    <td><b>Колонизация:</b> можно заселять земли, лимит +2</td>
                  </tr>
                  <tr>
                    <td><b>II</b><br><small>550</small></td>
                    <td><b>Банковское дело:</b> +5 с банка, стройка дешевле на 15%</td>
                    <td><b>Бронетанковый корпус:</b> танки +10% и 1-е условие найма</td>
                    <td>
                      <b>Инженеры и медицина:</b> мост 75 зол., до 5 колоний, иммунитет к болезням, лимит
                      +2
                    </td>
                  </tr>
                  <tr>
                    <td><b>III</b><br><small>700</small></td>
                    <td><b>Индустриализация:</b> заводы +20%, дроны и 2-е условие танков</td>
                    <td><b>Щит:</b> открывает ПВО, урон бомб −20%</td>
                    <td><b>Разведка:</b> точный размер армий соседей, лимит +3</td>
                  </tr>
                  <tr>
                    <td><b>IV</b><br><small>900</small></td>
                    <td><b>Урбанизация:</b> 5-й слот во всех провинциях</td>
                    <td><b>Стратегическое оружие:</b> бомбы и стратегический удар</td>
                    <td><b>Подпольная сеть:</b> шанс восстать после потери всех земель, лимит +2</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div class="wiki-tip">
              <b>Важно про танки:</b> чтобы нанимать танки на заводе, нужны <b>одновременно</b>
              «Бронетанковый корпус» (Военная II) и «Индустриализация» (Экономика III).
            </div>
          </template>

          <template v-else-if="active === 'war'">
            <h3>Расширение, армия и бои</h3>
            <ul>
              <li>
                <b>Мосты:</b> чтобы перейти реку (не зимой), нужен мост за <b>150 золота</b> (с
                Государством II — <b>75</b>). Достаточно владеть одним берегом.
              </li>
              <li>
                <b>Колонизация:</b> нужен фокус «Государство I», соседняя своя земля с пехотинцем,
                <b>150 золота</b> (127,5 с активным министром ин. дел) и <b>15 еды</b>. Занимает 1
                игровой день; земля переходит к вам с 12 жителями.
              </li>
              <li><b>Перенос столицы:</b> до 2 раз за сезон за 300 золота в мирное время.</li>
            </ul>

            <h4>Войска</h4>
            <div class="wiki-table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Отряд</th>
                    <th>Цена найма</th>
                    <th>Содержание</th>
                    <th>Сила</th>
                    <th>Где и лимит</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td><b>Пехота</b></td>
                    <td>40 зол.</td>
                    <td>3 еды</td>
                    <td>1</td>
                    <td>Казарма, до 20 на землю</td>
                  </tr>
                  <tr>
                    <td><b>Танк</b></td>
                    <td>250 зол. + 30 пром.</td>
                    <td>8 пром.</td>
                    <td>5</td>
                    <td>Завод, до 3 на землю</td>
                  </tr>
                  <tr>
                    <td><b>Крейсер</b></td>
                    <td>400 зол. + 50 пром.</td>
                    <td>12 пром.</td>
                    <td>8</td>
                    <td>Порт, до 2 на порт</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p>
              Если на расчёт не хватило промышленности, танки, крейсеры и ПВО отключаются до следующего
              полного снабжения. Отряд, который уже двигался или атаковал сегодня, отдыхает до нового
              дня.
            </p>

            <h4>Как проходит бой и удары</h4>
            <ul>
              <li>
                <b>Штурм:</b> нужна объявленная война (и отсутствие пакта о ненападении). На
                <b>холмах</b> защита получает <b>+25%</b>, активный генерал даёт ещё <b>+15%</b>. При
                равенстве сил побеждает защитник.
              </li>
              <li>
                <b>Флот:</b> крейсеры ходят между действующими портами и дерутся за море/берег, но
                захватить сушу может только сухопутный отряд.
              </li>
              <li>
                <b>Удары по соседнему врагу:</b> <b>Дрон</b> (120 зол. / 15 пром., 2,5 урона, ПВО ловит
                60%), <b>Бомба</b> (250 / 35, 6 урона + шанс снести здание и мост, ПВО ловит 40%),
                <b>Стратегический удар</b> (2000 / 300, ПВО не ловит — уничтожает гарнизон, 80% зданий и
                заражает землю на 6 дней).
              </li>
              <li>
                <b>Захват столицы:</b> снижает счастье жертвы на 15% и приносит трофей до 40% казны и еды
                (макс. 300 золота, не работает в карантине).
              </li>
              <li>
                <b>Подполье (Государство IV):</b> потеряв все земли, страна копит по +1 сопротивления в
                день. За 8 очков можно поднять восстание в бывшей провинции со слабым гарнизоном (до 2
                единиц).
              </li>
            </ul>
          </template>

          <template v-else-if="active === 'diplomacy'">
            <h3>Команда и роли в стране</h3>
            <p>
              Страной можно управлять вместе с друзьями. Каждый активный участник (кроме правителя)
              автоматически приносит в казну <b>+15 золота каждый день</b>, а должности дают отдельные
              бонусы (нужно хотя бы одно действие за последние 24 часа):
            </p>
            <div class="wiki-table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>Роль</th>
                    <th>Что может</th>
                    <th>Бонус активности</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td><b>Правитель</b></td>
                    <td>Всё управление, налоги, назначения, война, гос. фокусы</td>
                    <td>+1 к лимиту провинций</td>
                  </tr>
                  <tr>
                    <td><b>Министр экономики</b></td>
                    <td>Стройка, снос, биржа, обмен, экономические фокусы</td>
                    <td>Банки и заводы +10%</td>
                  </tr>
                  <tr>
                    <td><b>Генерал</b></td>
                    <td>Найм, движение, штурм, удары, мосты, колонии, военные фокусы</td>
                    <td>Найм и защита +15%</td>
                  </tr>
                  <tr>
                    <td><b>Министр ин. дел</b></td>
                    <td>Заявки, инвайты, договоры, альянсы, обмен</td>
                    <td>+2 маршрута, колония −15% золота</td>
                  </tr>
                  <tr>
                    <td><b>Житель</b></td>
                    <td>Карта, отчёты, чат страны и голосования</td>
                    <td>+15 золота в казну</td>
                  </tr>
                </tbody>
              </table>
            </div>

            <h4>Альянсы и дипломатия</h4>
            <ul>
              <li>
                <b>Альянс (1000 золота):</b> до 4 стран. Даёт общий обзор, проход по землям и мостам,
                совместную оборону и общий военный фонд (оплачивает казармы воюющих союзников).
              </li>
              <li>
                <b>Торговый маршрут:</b> приносит <b>+30 золота в день</b> каждой стороне. Нужна общая
                граница или рабочие порты у обоих, без войны и карантина. Базово 1 слот (+2 с министром,
                +1 за каждый торговый узел).
              </li>
              <li>
                <b>Пакт о ненападении (NAP):</b> на 8 или 16 дней — запрещает войну, штурмы и удары между
                сторонами.
              </li>
            </ul>

            <h4>Биржа, обмен и аренда войск</h4>
            <ul>
              <li>
                <b>Карантин новичка:</b> первые <b>4 игровых дня</b> после основания торговля и биржа
                закрыты (защита от перелива ресурсов).
              </li>
              <li>
                <b>Биржа и прямой обмен:</b> курс фиксирован — <b>1 еда = 1 золото</b>,
                <b>1 пром. = 3 золота</b>. Комиссия сделок <b>5%</b>, лимит оборота 300 золота за 8 дней.
              </li>
              <li>
                <b>Аренда отрядов:</b> союзники могут сдавать войска в аренду на 1–8 дней (плата 10% цены
                найма в день). Арендатор кормит отряд; атаковать владельца и его союзников нельзя.
              </li>
            </ul>
          </template>
        </section>
      </div>
    </article>
  </div>
</template>

<style scoped>
.wiki-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  background: #081e27b8;
  backdrop-filter: blur(4px);
  display: grid;
  place-items: center;
  padding: clamp(10px, 3vw, 28px);
}

.wiki-shell {
  width: min(940px, 100%);
  height: min(760px, 92dvh);
  background: var(--paper);
  color: #163c41;
  border-radius: 14px;
  border: 1px solid #d3efe144;
  box-shadow: 0 24px 64px #06171f80;
  display: grid;
  grid-template-rows: auto minmax(0, 1fr);
  overflow: hidden;
}

.wiki-head {
  background: var(--ink);
  color: var(--paper);
  padding: 16px 22px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  border-bottom: 1px solid #ffffff22;
}

.wiki-title {
  display: flex;
  align-items: center;
  gap: 14px;
}

.wiki-title svg {
  color: var(--gold);
  flex-shrink: 0;
}

.wiki-title h2 {
  margin: 0;
  font: 600 20px / 1.2 var(--serif);
}

.wiki-title p {
  margin: 2px 0 0;
  font-size: 13px;
  color: #d7ebe3b8;
}

.wiki-close {
  width: 40px;
  height: 40px;
  min-height: 40px;
  border-radius: 10px;
  color: var(--paper);
  background: #ffffff14;
  transition: background 0.15s;
}

.wiki-close:hover {
  background: #ffffff28;
}

.wiki-layout {
  display: grid;
  grid-template-columns: 220px minmax(0, 1fr);
  min-height: 0;
}

.wiki-nav {
  background: #f1eee0;
  border-right: 1px solid #163c411c;
  padding: 14px 10px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  overflow-y: auto;
}

.wiki-nav button {
  justify-content: flex-start;
  padding: 10px 12px;
  min-height: 42px;
  border-radius: 9px;
  font-size: 14px;
  font-weight: 500;
  color: #1c474f;
  text-align: left;
  transition:
    background 0.14s,
    color 0.14s;
}

.wiki-nav button:hover {
  background: #163c4112;
}

.wiki-nav button[aria-current="page"] {
  background: var(--ink);
  color: var(--paper);
  font-weight: 600;
}

.wiki-nav button[aria-current="page"] svg {
  color: var(--gold);
}

.wiki-body {
  padding: 24px 28px 32px;
  overflow-y: auto;
  line-height: 1.6;
}

.wiki-body h3 {
  margin: 0 0 12px;
  font: 600 24px / 1.25 var(--serif);
  color: var(--ink);
}

.wiki-body h4 {
  margin: 22px 0 10px;
  font: 600 16px / 1.3 var(--serif);
  color: var(--ink);
}

.wiki-body p {
  margin: 0 0 12px;
}

.wiki-body ul {
  margin: 0 0 14px;
  padding-left: 20px;
  display: grid;
  gap: 7px;
}

.wiki-body li::marker {
  color: #b77b1a;
}

.wiki-table-wrap {
  overflow-x: auto;
  margin: 12px 0 16px;
  border: 1px solid #163c411f;
  border-radius: 10px;
  background: #fffdf6;
}

.wiki-body table {
  width: 100%;
  border-collapse: collapse;
  font-size: 14px;
}

.wiki-body th,
.wiki-body td {
  padding: 9px 12px;
  text-align: left;
  border-bottom: 1px solid #163c4114;
  vertical-align: top;
}

.wiki-body th {
  background: #f1eee0;
  color: var(--ink);
  font-weight: 600;
  font-size: 13px;
}

.wiki-body tr:last-child td {
  border-bottom: none;
}

.wiki-tip {
  margin-top: 14px;
  padding: 12px 15px;
  border-radius: 10px;
  background: #f4c9682e;
  border-left: 4px solid #c98a1c;
  font-size: 14px;
}

@media (max-width: 720px) {
  .wiki-backdrop {
    padding: 0;
  }

  .wiki-shell {
    height: 100dvh;
    border-radius: 0;
    border: none;
  }

  .wiki-head {
    padding: 14px 16px;
  }

  .wiki-layout {
    grid-template-columns: 1fr;
    grid-template-rows: auto minmax(0, 1fr);
  }

  .wiki-nav {
    flex-direction: row;
    border-right: none;
    border-bottom: 1px solid #163c411c;
    padding: 8px 10px;
    overflow-x: auto;
    overflow-y: hidden;
    gap: 6px;
  }

  .wiki-nav button {
    white-space: nowrap;
    flex-shrink: 0;
    padding: 8px 12px;
    min-height: 38px;
  }

  .wiki-body {
    padding: 18px 16px 28px;
  }
}
</style>

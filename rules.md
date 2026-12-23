# Pravidla

Hráči jsou rozděleni do několika týmů. Cílem je obsazovat a držet stanoviště, získávat body a mít na konci hry nejvyšší skóre. Zbývající čas ukazuje aplikace a vítězí tým s nejvyšším počtem bodů na konci.

Každý hráč potřebuje mobilní telefon s touto webovou aplikací a pásku z krepového papíru v barvě svého týmu. Pokud je potřeba ještě něco, je to v části Souboje.

Členové každého týmu začínají hru na své základně, kde si uvážou pásku kolem paže mezi ramenem a loktem. Začátek hry oznamuje aplikace.

## Tato hra

- Hra trvá **90 minut**.
- Adresa aplikace: TODO
- Organizátor se nachází v jídelně.

## Herní plocha a bezpečnost

Hraje se jen na herní ploše, jinde je zakázáno se pohybovat. Pokud ji organizátoři vyznačili, je na mapě v aplikaci jako fialová oblast. Jinak ji vymezí před začátkem hry. Dávejte pozor na terén, ať se nezraníte. Dodržujte pravidlo NK.

Na herní ploše se nachází stanoviště s kódy, jakožto i základny jednotlivých týmů, které jsou propojeny pomocí hran v aplikaci. Každý tým má svoji základnu. Základny cizích týmů nejde dobývat, slouží především k oživování členů daného týmu. Ostatní stanoviště však již dobývat lze. Stanoviště se skládá z nálepky, která obsahuje název stanoviště, QR nebo Aztec kód a kód pro ruční zadávání. Tuto nálepku nijak nezakrývejte ani neodstraňujte. Název stanoviště zobrazíte v aplikaci kliknutím na příslušný bod na mapě a dost často slouží jako upřesnění polohy.

## Obsazování stanovišť

Obsazování probíhá přes kód ve webové aplikaci. Hráč doběhne ke stanovišti a naskenuje jeho kód. Skenování lze provést 3 způsoby: naskenováním pomocí modulu ve webové aplikaci, naskenováním přes vlastní skenovací aplikaci, a ručním zadáním kódu. Tím začne obléhání stanoviště. Obléhat lze pouze stanoviště, které sousedí s územím spojeným se základnou daného týmu (tj. se souvislou komponentou navázanou na vlastní základnu). Během obléhání není potřeba, aby se hráč nacházel u kódu. Pokud ale tým během obléhání ztratí spojení stanoviště se svou základnou, obléhání se zruší.

Pokud během 1 minuty naskenuje stejné stanoviště jiný tým, obléhání se okamžitě přeruší a zahájí vlastní obléhání. Pokud daný tým území již vlastní, pouze se zruší obléhání. Jestliže tým obléhání udrží celou 1 minutu, stanoviště dobyje. Za dobytí získá tým 5 bodů.

## Bodování

Za každou další celou minutu držení stanoviště: +1 bod. Pokud tým stanoviště ztratí a později ho znovu dobude, získá pouze `min(počet minut od ztráty, 5)` bodů. Po skončení hry získá každý tým +10 bodů za každé jím držené stanoviště (základna se nepočítá).

## Souboje

Bojuje se **pěnovými meči**. Každý hráč má jeden meč a **3 životy**. Kdo dostane platný zásah, ztratí jeden život. Kdo ztratí poslední, je mrtvý a musí se oživit na své základně.

Páska jen ukazuje, ke kterému týmu hráč patří, a musí být po celou dobu hry vidět. V souboji se nestrhává. Když spadne, hráč o život nepřijde, ale co nejdřív si ji znovu uváže.

Souboj stojí na poctivosti: **zásah vždy hlásí ten, kdo ho dostal**, a to i když si ho nikdo jiný nevšiml. Útočník se smí zeptat „Zásah?“, ale nerozhoduje o něm.

### Co je zásah

Zásah je úder, který splňuje **všechny** tyto podmínky:

- Hráč ho vedl čepelí meče, který drží v ruce.
- Čepel dopadla na **trup** (i záda), **paži** od ramene po zápěstí, nebo **nohu** od kyčle po kotník.
- Dopadla tam přímo, tedy se předtím nedotkla soupeřova meče.
- Úder byl zřetelný. Nemusí být silný, stačí, že ho zasažený jasně ucítil. Na hráče s telefonem v ruce stačí lehký dotek, viz níže.

Oblečení a batoh se počítají jako část těla, kterou zakrývají. Kdo si úder schválně kryje rukou nebo nohou, dostal zásah, i když čepel dopadla na dlaň nebo chodidlo.

### Co není zásah

- Úder do dlaně, prstů nebo chodidla, pokud se jimi hráč schválně nekryl.
- Bodnutí. Je navíc zakázané.
- Úder do meče.
- Lehké škrtnutí, otření o oblečení nebo přiložení čepele k tělu bez úderu. Výjimkou je hráč s telefonem v ruce.
- Úder jílcem, rukou nebo hozeným mečem. Takové údery jsou navíc zakázané.
- Úder od spoluhráče.
- Úder od hráče, který je mrtvý nebo se právě stahuje po zásahu.
- Úder do hráče, který je mrtvý, stahuje se po zásahu nebo leží na zemi.
- Úder do **hlavy, krku nebo rozkroku**. Takový úder je zakázaný. Schválně nastavovat tato místa úderu je také zakázané.

### Co dělat po zásahu

1. Nahlas řekněte „Zásah“ a kolik životů vám zbývá, například „Zásah, zbývají dva“.
2. Zvedněte meč nad hlavu a ustupte aspoň 3 kroky od všech soupeřů.
3. Nahlas napočítejte do tří. Pak skloňte meč a můžete znovu bojovat.

Dokud máte meč nad hlavou, nikdo na vás nesmí útočit, bránit vám v ústupu ani jít za vámi. Vy zatím nesmíte útočit, krýt spoluhráče ani skenovat kódy.

Po posledním životě řekněte „Mrtvý“ a jděte se oživit.

### Souboj více hráčů

- Bojovat může libovolný počet hráčů i týmů najednou a kdokoliv se smí kdykoliv přidat.
- Na jednoho hráče smí najednou útočit libovolný počet soupeřů. Když ho někdo zasáhne, všichni mu uvolní cestu k ústupu.
- Zásah platí od kteréhokoliv soupeře, i zezadu nebo od někoho, koho si zasažený nevšiml.
- Po zásahu se stahuje jen zasažený hráč, ostatní bojují dál.
- Zasáhne-li hráče více soupeřů, než se stihne začít stahovat, ztratí jen **jeden** život.
- Zasáhnou-li se dva hráči současně, nebo není jasné, kdo byl první, ztratí život **oba**.
- Úder, který byl už na cestě, když byl jeho útočník zasažen, platí. Úder začatý až potom neplatí.

### Souboje u stanovišť a telefon v ruce

Bojovat se smí i přímo u stanovišť a základen. Na toho, kdo **drží v ruce telefon**, třeba protože skenuje kód, se ale smí útočit **jen lehkým dotekem meče**:

- Čepel mu jen zlehka přiložte na trup, paži nebo nohu. Takový dotek je platný zásah a hráč přijde o život jako při každém jiném.
- Sekat do něj je zakázané a takový úder zásah není. Do ruky s telefonem ani do telefonu nemiřte vůbec.
- Kdo drží telefon, se nesmí krýt ani útočit, je v danou chvíli bezbranný. Nejdřív musí telefon schovat.
- Po zásahu platí totéž co jindy: ustoupit, napočítat do tří a teprve pak znovu skenovat.

### Bezpečnost v souboji

- Údery brzděte. Cílem je se dotknout, ne způsobit bolest. Nesekejte plnou silou.
- **Nebodejte.** Povolené jsou jen seky.
- Je zakázáno do soupeře strkat, držet ho, kopat, podrážet nebo mu chytat meč.
- Upadne-li někdo, nechte ho vstát. Dokud nestojí, neútočí ani on. Lehat si schválně, aby na vás nikdo nemohl, je zakázané.
- Kdo upustí meč, může být dál zasažen. Smí si pro něj dojít, utéct, nebo se vzdát.
- Kdo nechce bojovat, řekne „Vzdávám se“. Tím je mrtvý a nikdo na něj už neútočí.
- Při zranění, rozbitých brýlích nebo jiném nebezpečí zavolejte **„STOP!“**. Všichni v okolí okamžitě přestanou bojovat a pokračují, až když je vše v pořádku.
- Bojuje se jen meči od organizátorů nebo těmi, které organizátor před hrou schválil. S poškozeným mečem, zvlášť když je cítit nebo vidět tvrdé jádro, přestaňte bojovat a vyměňte ho u organizátora.

### Smrt a oživení

Mrtvý hráč zvedne prázdnou ruku, meč drží čepelí k zemi a nejkratší rozumnou cestou odejde k základně svého týmu. Nesmí bojovat, skenovat stanoviště ani jinak zasahovat do hry.

Na základně naskenuje její kód. Tím se oživí a má zase **3 životy**. Aplikace se ho zeptá, který tým ho zabil: je to ten, který mu vzal poslední život nebo kterému se vzdal. Počty zabití a oživení jsou vidět ve statistikách, na body nemají vliv.

Životy se jinak nedoplňují. Kdo ještě nějaký má, kód své základny neskenuje.

### Když se neshodnete

Platí slovo toho, kdo měl být zasažen. Pokud ani on neví, zásah neplatí, oba ustoupí o 3 kroky a začnou znovu. Opakované spory hlaste organizátorovi. Ten může hráče, který zásahy nepřiznává nebo bojuje nebezpečně, ze soubojů nebo z celé hry vyloučit.

## Aplikace

Dotazy ke hře pište organizátorům v aplikaci na stránce Zprávy. Při skenování aplikace organizátorům ukáže přezdívku hráče a jak daleko od stanoviště je podle GPS jeho telefon.

## Ostatní

Jako pomůcky ve hře je dovoleno používat i technických vymožeností (dalekohledy, vysílačky, mobilní telefony, světlomety apod.) při současném zaručení bezpečnosti ostatních hráčů. V rámci pravidla Fair play je zakázáno rušit cizí vysílání, odposlouchávat cizí frekvence a nabourávat se do systému ostatních hráčů.

Je zakázáno používat v průběhu hry jakýchkoliv vozidel, létajících strojů, jakož i bicyklů, koloběžek, kolečkových bruslí, skateboardů a plavidel všeho druhu.

Ačkoliv kooperaci mezi teamy pravidla explicitně nezakazují, je vhodné se jí v zájmu dodržení ducha pravidel vyhnout.

Veškeré spory, stížnosti hráčů a nejasnosti v pravidlech řeší organizátor hry. Stejně tak může upřesnit výklad pravidel, pokud hráčům není zřejmý. Kde ho během hry najdete, oznámí před začátkem, a vždy mu můžete napsat v aplikaci. V případě, že dojde krepový papír na základně, organizátor na vyžádání dodá další. Stejně tak ho kontaktujte, pokud dojde k poškození stanoviště.

// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers

// The words of the chat filter (chatwords.go), written by hand from common use and compared with the public list LDNOOBW. An asterisk
// at an end stands for any letters, an underscore joins the words of a phrase, and lookalike letters need no entry of their own. A
// word that is an ordinary one in another language of the players, or a name, is left out unless it is far more often meant badly.
const (
	// blockedText are the slurs, threats, the calls to suicide, the abuse of children, Hitler and the praise of Nazis: a line with one is not delivered.
	blockedText = `
		nigger* nigga niggas niggaz nigguh* niggah* nigg niggs nig nigs niglet* nignog* nig_nog* nigress* negress* sandnig* sand_nig* wigger*
		wigga wiggas jiggaboo* pickaninn* piccaninn* porch_monkey* porchmonkey* jungle_bunny jungle_bunnies junglebunn* darkie darkies
		 golliwog* coon coons coonass* kaffir kaffirs kaffer kaffern tarbaby tar_baby spearchucker* spear_chucker* moon_cricket* mooncricket*
		kike kikes kyke* heeb heebs yid yids zhid zhids zhyd* jewboy* christ_killer*
		chink chinks chinky chinkie* chinaman chinamen ching_chong* chingchong* ching_chang* gook gooks zipperhead* zipper_head* slant_eye*
		slanteye* jap japs paki pakis pajeet* jeet jeets poo_in_loo currymuncher* curry_muncher* dothead* dot_head*
		raghead* rag_head* towelhead* towel_head* cameljockey* camel_jockey* sand_monkey* sandmonkey* muzzie muzzies muzrat* muzzrat*
		spic spics spick spicks wetback* wet_back wet_backs beaner beaners redskin* injun injuns squaw squaws
		honky honkies honkey* wop wops dago dagos polack* pikey* gyppo*
		faggot* fagot fagots fagget* faggit* faggy fag fags fagg faggs fgt fgts phaggot* phag dyke dykes lesbo lesbos lezbo* lezzie* homo homos
		tranny trannies trannie* shemale* she_male* troon troons batty_boy* battyboy* poofter* sodomite* fudgepacker* fudge_packer*
		carpetmuncher* carpet_muncher* buttpirate* butt_pirate*
		retard retards retarded retardedly retart retarts retarted mong mongs mongoloid* spaz spazz spastic spastics spacker*
		kys kysbro killyourself killurself kill_yourself kill_yourselves kill_urself kill_ur_self kill_your_self kill_yo_self neck_yourself neck_urself hang_yourself
		hang_urself end_yourself go_kill_yourself slit_your_wrist* drink_bleach
		hitler* hitlar* hitlur* sieg_heil* siegheil* mein_fuhrer mein_fuehrer mein_kampf meinkampf gas_the_jew gas_the_jews gas_all_jew gas_all_jews gas_jews kill_the_jew kill_the_jews kill_all_jew kill_all_jews kill_all_the_jew kill_all_the_jews
		kill_jews dirty_jew dirty_jews dirty_jewish filthy_jew filthy_jews filthy_jewish jew_rat jew_rats jewrat* holohoax* juden_raus arbeit_macht_frei untermensch* white_power white_pride ku_klux* kukluxklan*
		гитлер* зиг_хайль *ヒトラー* *希特勒* *히틀러* هتلر
		*nigger* *nigga* *niglet* *faggot* niga nigas niggar niggars niggor* niggur* nlgger* nlgga* n_gger* n_gga* ni_gger* ni_gga* nig_ger* nig_ga* nigg_er* nigg_a n_igger* n_igga* n_i_gg*
		f_ggot* fa_ggot* fag_got* f_aggot* f_ag f_ags r_tard* re_tard* ret_ard* ret_rd* rtard rtards retardz tards fagbag* fagtard* fagbomb* faget fagit fagz battyboi* batty_boi*
		africoon* darkey darkeys whigger* gollywog* jiggabo* zigabo* bootlip* wagon_burner* gin_jockey* petrol_sniffer* petrolsniffer* slopehead* tacohead* diaper_head*
		diaperhead* mayonnaise_monkey* sheeny sheeney* hymie hymies shylock* half_breed* halfbreed* half_caste* halfcaste* coolie coolies pancake_face* abbos boong boongs abeed honkie honkies
		eyetie* peckerwood* camel_jock* cameljock* khokhol* katsap* palesimian* pick_cotton picking_cotton cotton_picking go_back_to_mexico go_back_to_china go_back_to_india
		go_back_to_your_country whitepower* whitepride* klansman klansmen race_war race_traitor* white_genocide day_of_the_rope kill_all_muslim* kill_all_blacks kill_all_black_people kill_all_gays kill_all_gay_people kill_all_whites kill_all_white_people
		kill_all_asian* kill_all_arab* kill_all_mexican* kill_all_trans kill_all_transgender* kill_all_indian* kill_all_palestin* kill_all_israel*
		kill_urselves kill_ur_selves killurselves killyourselves kill_yourselfs go_shoot_yourself go_shoot_urself shoot_yourself_in_the_head rope_yourself rope_urself unalive_yourself unalive_urself go_commit_suicide should_commit_suicide
		hope_you_die_irl hope_u_die_irl hope_you_get_cancer hope_u_get_cancer hope_your_mom_dies hope_your_family_dies kill_your_family slit_your_throat* slit_ur_throat* rape_you rape_u rape_your rape_ur
		shoot_up_the_school shoot_up_your_school school_shooter* school_shooting*
		child_porn* childporn* kiddie_porn* kiddy_porn* kid_porn* csam pthc lolicon* touch_kids touches_kids touching_kids touch_children touches_children kid_toucher* child_molest* kid_diddler*
		kiddy_diddler* child_predator* sex_with_kids sex_with_children
		mudslime* dune_coon* porch_ape* cotton_picker* cottonpicker* go_back_to_africa negroid* groid groids wog wogs libtard* fucktard*
		maricon maricones marica maricas sudaca sudacas viado viados sapatao crioulo crioulos bougnoul* negre negres youpin* tapette*
		tarlouze* schwuchtel* kanake kanaken neger negern nigger* zigeuner* judensau* frocio froci ricchione* negraccio flikker* ciota
		cioty czarnuch* pedzio ibne ibneler top_kafa nekru neekeri* hintti
		*пидор* *пидар* пидр пидрила pidor* pidar* pidoras* ниггер* нигга* жид жиды жидов* хач хачи чурка чурки чуркобес* хохол хохлы кацап*
		*黑鬼* *支那* *死ね* *찐따* 짱깨* 쪽바리* 깜둥이* 느금마* 니애미* jigaboo* jiggerboo* bulldyke* bull_dyke* neonazi* nambla
		gouine* paneleiro* pedik pediki педик педики педиков педика kampflesbe* cingene* culatton* recchion* froscio* ryssa ryssat mutakuono* buzna buzerant*
		chinki hijra *ニガー* لوطي`

	// starredText are the curse words, the sexual ones and the politics that start fights: asterisks for a player whose option hides them.
	starredText = `
		*fuck* fuk fuks fuker* fuking* fukin fck fcks fcker* fcking* fcked fuc fuq fuxk* fuk_off phuck* phuk* fook fooking motherf mofo mofos mf mfs mfer*
		mthrfckr* effing wtf stfu gtfo omfg ffs fml
		*shit shits shitty shitter* shitting* shithead* shithol* shitshow* shitbag* shitface* shitload* shitlord* shitpost* shitstorm* shitstain*
		shittier shittiest shite shites shiet sht bullshit* bullsht dipshit*
		*bitch* biatch* biotch* beotch* bytch* btch btches cunt cunts cunty cunting cuntface* cuntbag* kunt kunts cnt
		ass asses azz *asshol* ass_hol* azzhol* asshat* asswipe* assclown* assface* assbag* asslick* assmunch* asskiss* assbandit* dumbass* jackass*
		fatass* smartass* lardass* lazyass bigass arse arses arsehol* arsehead* butthol* butt_hol* bunghol* bumhol*
		dick dicks dik diks dickhead* dick_head* dickwad* dickface* dickbag* dickless dickrid* dick_rid* dicksuck* dick_suck* cock cocks cocksuck*
		cock_suck* cockhead* cockblock* prick pricks penis penises pussy pussies pussys pusy pusies pussi vag vagina* vajayjay* cooch coochie*
		cooter clit clits clitoris* boner boners boob boobs booby boobies tit tits titty titties tiddies nipple* ballsack* ball_sack* ballsac
		nutsack* nut_sack* scrotum* testicle* labia
		cum cums cumming cumshot* cumslut* cumdump* cumstain* cumbucket* jizz* jism splooge* ejaculat* orgasm* masturbat* jerkoff* jerk_off
		jerking_off jackoff* jack_off jacking_off wank wanks wanker* wanking fap fapping fapped blowjob* blow_job* handjob* hand_job* footjob*
		rimjob* rim_job* deepthroat* deep_throat* gangbang* gang_bang* bukkake* creampie* dildo* buttplug* butt_plug* fleshlight* porn porno*
		porns pornhub* pr0n hentai* nudes horny milf milfs dilf dilfs hoe hoes skank* slut thot thots hooker hookers
		prostitut* harlot* trollop* bimbo* cuck cucks cuckold* bdsm bondage doggystyle doggy_style strapon* strap_on
		*bastard* bollock* bollox bugger* buggery tosser* twat* knobhead* knob_head* bellend bellends bell_end minge mingebag* wazzock* slag slags
		piss* crap craps crappy bullcrap damn* dammit* goddam* god_dam* hell douche* scumbag* scum_bag* turd turds numbnuts schmuck*
		arsed bum_boy* negro negros negroes negra negras midget midgets sperg* ladyboy*
		nazi nazis nazism nazist nazista nazisti nazistas nazister nazisme nazismo nazismus nazizm* adolf fuhrer fuehrer himmler* goebbels* goebels* mengele* eichmann*
		gestapo* wehrmacht* waffen_ss third_reich drittes_reich dritten_reich dritte_reich holocaust* holokaust* auschwitz* hakenkreuz* нацист* холокост* освенцим*
		mussolini* stalin pol_pot saddam_hussein bin_laden binladen* al_qaeda* alqaeda* taliban* epstein* *ナチス* *纳粹* 나치
		f_ck f_cks f_cked f_cker* f_cking* f_uck* fu_ck* fuc_k* f_u_ck* fcuk* fvck* fxck* fuxor fukkin* fukkah fukwit* fuktard* sh_t sh_ts sh_tty sh_it sh_its b_tch* b_itch* bi_tch* c_nt c_nts
		*cunt* pussy* ashole* ahole aholes assbang* assblast* asshead* assmonkey* assram* asssuck* asswad* assjack* asslover* assbite* buttmunch* buttface* buttstain* buttwipe* buttbang* ballbag* balllick*
		knobend knobends nobhead* prickhead* shitass* shitbrain* shitcunt* shitdick* shiteat* shithouse* shitted shity basterd basterds minger mingers twunt* gaylord gaytard* gaywad* sissy sissies cuntboy
		dickgirl* dickpic* dick_pic* dickhole* dickweed* dicklick* dickslap* dickmunch* cocksmok* cockmunch* cocklick* cockrid* cockmongler* cockknocker* cumguzzl* cumjockey* cumsuck* cumqueen* cumfest*
		bigtits titjob* titwank* chode chodes choad choads poon punani* gooch spunk sperm sperms jizz jizm jism* masterbat* masterb8 masturb8 sex sexo sexting sextoy* sexcam* sexslave* sex_slave* onlyfans only_fans xvideos xnxx xhamster
		xtube chaturbat* brazzers rule34 gokkun* fetish* foot_fetish panties ballgag* ball_gag* blumpkin* rusty_trombone* donkey_punch* tubgirl* meatspin* bluewaffle* blue_waffle* lemonparty* lemon_party* tentacle_porn
		loli lolis groomer groomers date_rap* daterap* tgirl* white_trash whitetrash* trailer_trash trailertrash*
		cocaine heroin meth fentanyl* crackhead* doxx* doxed doxing isis jihad* boko_haram charlie_kirk george_floyd andrew_tate erdogan* macron desantis
		israel* netanyahu* palestin* gaza hamas hezbollah* hizbollah* intifada* zionis* zionazi* sionis* trump biden putin* zelensk* obama kamala_harris kim_jong_un
		xi_jinping khamenei* израил* нетаньяху путин* зеленск* трамп* *以色列* *习近平* نتنياهو اسرائيل إسرائيل ישראל נתניהו
		rape raped rapes raping rapist* molest molests molested molester* molesting molestation* pedo pedos pedophil* paedo* incest* bestial* beastial* zoophil* queef* smegma* felch*
		fellat* felat* cunnilingus* cunilingus* anal anally anus anuses anilingus* rectum* golden_shower* sodomy sodomi* upskirt*
		orgy orgies erotic* erection* threesome* fingering fisting fisted
		puta putas puto putos putita* putada* mierda* pendej* cabron* joder* jodete jodido* cono conos verga vergas culo culos culero culeros culera culeras chinga*
		chingu* chingo chingon* pinche hijueput* hijoeput* hijo_de_puta hijos_de_puta malparid* gonorrea* carajo* gilipoll* polla pollas
		follar mamahuevo* mamaguevo* mamon conchatumadre* concha_tu_madre concha_de_tu_madre ptm hdp zorra zorras ojete panocha* chupame*
		caralho* porra porras foder fodase foda_se foda fodido* buceta* boceta* merda merdas filho_da_puta fdp cuzao cuzoes arrombad* vadia
		vadias pqp vsf vtnc krl punheta* piroca* puta_que_pariu vai_tomar_no_cu desgracad*
		putain* pute putes merde merdes merdique* connard* connass* salope* salopard* encul* enfoire* batard* couille* branleu* branler ntm
		nique_ta_mere niquer nique fils_de_pute ta_gueule bordel_de_merde chatte
		scheis* arschloch* arsch hurensohn* huren hure fotze* wichser* wichse schlampe* fick ficken ficker* fickt gefickt verpiss* missgeburt*
		spast spasti spasten miststuck* mistkerl* pimmel* titten drecksau*
		cazzo cazzi stronz* vaffanculo* fanculo puttan* coglion* minchia* troia troie figa porco_dio porcodio dio_cane diocane bastardo
		merdaccia pompino* sborr*
		kut kutwijf* klootza* kanker* hoer hoeren neuk neuken neukt godverdom* teringlij* tyfuslij* eikel
		kurwa* kurwy kurwo kurwiarz* chuj* huj huja jebac* jebany* jebana* jebane pierdol* spierdal* wypierdal* pizda* pizdy skurwysyn* skurwiel*
		dupa cipa cipy
		cyka* suka blyat* bliat* blyad* pizdec* huylo* nahui nahuy yebat* yob_tvoyu_mat mudak* zalupa*
		сука суку сукой суки блят* бляд* ебат* ебан* ебал* ебис* ебну* ебло* уеб* *наеб* сучк* бля хуй* нахуй* похуй* нехуй* нихуй* дохуй* хуе* охуе* нехуе* нихуе* хуя* нахуя* нихуя* дохуя* охуя* хуи* охуит* *пизд* *заеб* *выеб* *мудак* *мудил*
		гандон* гондон* залуп* шлюх* *долбоеб* дерьмо* говно* жопа жопы жопу дроч* манда
		orospu* siktir* sikerim sikeyim sikik* sikis amk aminakoy* amina_koy* yarrak* yarak* gotveren* got_veren kahpe* pezevenk*
		fitta fittor kuk javla* javlar knulla knullar knullad faen kusse pikk
		perkele* vittu* vitun saatana* kyrpa* huora* paska kusipaa*
		kurva* curak* pici jebat* zmrd* kokot* hovno* mrdat*
		putangina* putang_ina* tangina* tang_ina gago gagong kingina* pakyu* ulol
		madarchod* bhenchod* behenchod* bhosdi* bhosad* chutiya* chutiye* gandu gaandu* randi_ka lavda bsdk mkc bkl
		kontol* memek* bangsat* ngentot* jancok* pepek* pantat*
		*씨발* 시발 씹새* 씹년* 새끼 *씨팔* *병신* *개새끼* *좆* *지랄* *썅* *창녀* ㅅㅂ ㅆㅂ ㅂㅅ ㅄ ㅈㄹ ㅗㅗ
		*傻逼* *傻屄* *煞笔* *操你* *肏* *他妈的* 妈的* *草泥马* *婊子* *贱人* *鸡巴* *屌* *屄* *狗屎* *王八蛋* cnm nmsl wcnm
		くそ クソ* *ちんこ* *チンコ* *まんこ* *マンコ* *ちんぽ* *チンポ* *きちがい* *キチガイ* kuso
		شرموط* *كسمك* كس_امك *قحب* *متناك* kosomak kos_omak sharmouta* sharmoot*
		whitey *whore* slut* camslut* nympho* necroph* coproph* dominatrix circlejerk* circle_jerk* cornhol* cum_dump* fingerbang* finger_bang* futanari
		genital* goatse goregasm* jailbait* jail_bait kinky lolita* muffdiv* muff_div* nude nudity pedobear* poontang* punany* poonani* queaf*
		quim schlong* semen shota shotacon smut smutty spooge* swastika* topless tribadism vulva* voyeur* xxx yaoi vibrator* viagra
		double_penetrat* dry_hump* camel_toe* cameltoe* wet_dream* strip_club* dirty_sanchez cleveland_steamer pubes femdom* rimming nsfw
		jilipoll* hijaput* hijoput* soplapoll* chupapoll* lameculo* follador* bollera* tetas mamada* ramera* capullo* kapullo*
		salaud* emmerd* foutre trou_du_cul branlett* chier chiasse* pouffiass* merdeu* nutte nutten muschi muschis wichs* arschfick* arschleck* votze*
		cabrao cabroes cacete bosta corno cornos xana xochota* chochota* xoxota* bicha bichas veado veados
		pizd* zaebis* zaebal* хую еб твою_мать ублюд* сволоч* мандавош* мудо* говню* жополиз* svoloch* shalava*
		dziwka dziwki dziwko kutas* zajebi* pojeb* popierdol* wkurw* ruchac* gowno* fiut pieprz* cazzat* cazzon* mignott* bagasci* baldracc*
		bocchin* scopare trombare fottere fottiti fottut* rompicoglion* leccacul* merdos* zoccol* porca_madonna porca_troia incazz* minchion*
		hoertje* hoerig* hoerenj* hoerenl* hoerenz* klote kloten klojo* naaien hufter* amcik* amcig* siktim siktig* tasak* tasag* kaltak* kaltag*
		runka* rovhal* rovknull* helvete mulkku* runkku* runkkar* nussi* paskiai* pillu* hevonperse* picus mamrd* prdel* zkurvysyn*
		behen_chod* beti_chod* madar_chod* choot* chutia* gaand gaandu loda lodu haramzad* harami jhant* bhadva bhadwa bhadwe tatti
		chinaal teri_maa_k* kantot* jakol* burat bayag*
		미친놈* 미친년* 미친새끼* 개자식* 니기미* 쌍놈* 잡년* 화냥년* 섹스* 포르노* 씹창* 엠창* 엄창* 염병* 호로새끼* 호로자식*
		*你妈的* *他妈* *她妈的* *干你娘* *干你妈* *傻比* *妓女* *强奸* *做爱* *口交* *仆街* *屁眼* *骚货* *贱货* *狗日的*
		*セックス* *ファック* *ビッチ* *オナニー* *フェラチオ* 畜生 *عاهرة* طيز كس زب عرص *منيوك*`

	// fineText are ordinary words that a word of the lists with a letter doubled would take, and names that hold one.
	fineText = `assess assessed assesses assessing assessment* rapped rapper* rapping rappel* fodder* shiite* phuket* jaap kyss kaffee* скипидар* annus rappe pissarr* pissenlit* pollack* mammon*
		bonner* annal annals woop woops wopp mishit* dikshit* analog* analy* cummin* cunning* woog ausschwitz* eppstein* putting puttin puting stallin gazza bidden hämmas snigger* niggard niggardl* scunthorpe* cunta cuntac* cuntan* cuntasi* lolli lollis pussycat* pussywillow* pussyfoot*
		en_retard du_retard de_retard le_retard un_retard ce_retard mon_retard ton_retard son_retard votre_retard retard_de retard_sur
		mit_fag dit_fag mitt_fag ditt_fag et_fag hvilket_fag hvilke_fag fag_er hola_kike soy_kike gracias_kike vamos_kike kike_hernandez`
)

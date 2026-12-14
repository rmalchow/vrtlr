// Generates the golden files in internal/thyme/testdata/golden with the real
// Thymeleaf 3.0.11 (the version Spring Boot 2.2 shipped), standard dialect.
// The cases here must match internal/thyme/golden_test.go.
//
//   M=~/.m2/repository
//   CP=$M/org/thymeleaf/thymeleaf/3.0.11.RELEASE/thymeleaf-3.0.11.RELEASE.jar:$M/org/attoparser/attoparser/2.0.5.RELEASE/attoparser-2.0.5.RELEASE.jar:$M/org/unbescape/unbescape/1.1.6.RELEASE/unbescape-1.1.6.RELEASE.jar:$M/ognl/ognl/3.0.8/ognl-3.0.8.jar:$M/org/javassist/javassist/3.25.0-GA/javassist-3.25.0-GA.jar:$M/org/slf4j/slf4j-api/1.7.36/slf4j-api-1.7.36.jar
//   javac -cp $CP -d /tmp/gold Gold.java
//   java -cp $CP:/tmp/gold Gold internal/assets/templates internal/assets/i18n internal/thyme/testdata/golden internal/thyme/testdata/custom
import org.thymeleaf.*;
import org.thymeleaf.context.*;
import org.thymeleaf.templateresolver.*;
import org.thymeleaf.messageresolver.*;
import org.thymeleaf.templatemode.TemplateMode;
import java.util.*;
import java.io.*;
import java.nio.file.*;

public class Gold {
  public static class Link {
    String url,title,desc,image,mnemonic,id;
    public Link(String id,String url,String title,String desc,String image,String mnemonic){this.id=id;this.url=url;this.title=title;this.desc=desc;this.image=image;this.mnemonic=mnemonic;}
    public String getUrl(){return url;} public String getTitle(){return title;} public String getDesc(){return desc;}
    public String getImage(){return image;} public String getMnemonic(){return mnemonic;} public String getId(){return id;}
  }
  static Properties load(String f) throws Exception { Properties p=new Properties(); try(Reader r=new InputStreamReader(new FileInputStream(f),"UTF-8")){p.load(r);} return p; }
  public static void main(String[] a) throws Exception {
    String tdir=a[0], i18n=a[1], out=a[2];
    final Properties en=load(i18n+"/messages.properties");
    final Properties de=new Properties(); de.putAll(en); de.putAll(load(i18n+"/messages_de_DE.properties"));
    TemplateEngine te=new TemplateEngine();
    FileTemplateResolver r=new FileTemplateResolver(); r.setPrefix(tdir+"/"); r.setSuffix(".html"); r.setTemplateMode(TemplateMode.HTML); r.setCharacterEncoding("UTF-8");
    te.setTemplateResolver(r);
    te.setMessageResolver(new AbstractMessageResolver(){
      public String resolveMessage(ITemplateContext c, Class<?> o, String key, Object[] args){ Properties p=c.getLocale().toString().equals("de_DE")?de:en; return p.getProperty(key);}
      public String createAbsentMessageRepresentation(ITemplateContext c, Class<?> o, String key, Object[] args){return "??"+key+"_"+c.getLocale()+"??";}
    });
    String inc="<div class=\"alert\">inc & <b>x</b></div>";
    Link full=new Link("aB3_-x","https://example.com/a?b=1&c=\"2\"","Title <&> \"q\" 'x'","Desc & more","https://example.com/i.png?a=1&b=2","word_one_two");
    Link empty=new Link("Zz9","https://example.org/",""," ","","alpha_beta_gamma");
    Link nul=new Link("Nn1","http://example.net/x y",null,null,null,"m_n_o");
    Link noimg=new Link("Ab","https://x.example/","T",null,null,"a_b_c");
    Object[][] cases = {
      {"index","index_get_en","en_US", new Object[]{"include",inc}},
      {"index","index_get_de","de_DE", new Object[]{"include",inc}},
      {"index","index_empty_en","en_US", new Object[]{"url","","hasError",false}},
      {"index","index_error_en","en_US", new Object[]{"url","foo\"<&>'bar","hasError",true,"error","invalid URL"}},
      {"index","index_error_de","de_DE", new Object[]{"url","x","hasError",true,"error","URL too long"}},
      {"shortened","shortened_full","en_US", new Object[]{"url","example.com","hasError",false,"mnemonic","word_one_two","target","https://vrtlr.de/aB3_-x","link",full,"include",inc,"qr","data:image/png;base64,iVBORw0KGgo+/="}},
      {"shortened","shortened_notitle","en_US", new Object[]{"url","example.org","hasError",false,"mnemonic","alpha_<b>&","target","http://127.0.0.1:8080/Zz9","link",empty,"include",inc,"qr","data:image/png;base64,AAAA"}},
      {"shortened","shortened_null","de_DE", new Object[]{"url","example.net","hasError",false,"mnemonic","m_n_o","target","http://127.0.0.1:8080/Nn1","link",nul,"include","","qr","data:image/png;base64,AAAA"}},
      {"longer","longer_full","en_US", new Object[]{"link",full,"meta","10; url = "+full.url,"include",inc}},
      {"longer","longer_notitle","en_US", new Object[]{"link",empty,"meta","10; url = "+empty.url,"include",inc}},
      {"longer","longer_null","de_DE", new Object[]{"link",nul,"meta","10; url = "+nul.url,"include",inc}},
      {"longer","longer_noimage","en_US", new Object[]{"link",noimg,"meta","10; url = "+noimg.url,"include",inc}},
      {"shortened","shortened_noimage","en_US", new Object[]{"url","x","hasError",false,"mnemonic","a_b_c","target","https://vrtlr.de/Ab","link",noimg,"include",inc,"qr","data:image/png;base64,AAAA"}},
    };
    if(a.length>3){
      TemplateEngine te2=new TemplateEngine();
      FileTemplateResolver r2=new FileTemplateResolver(); r2.setPrefix(a[3]+"/"); r2.setSuffix(".html"); r2.setTemplateMode(TemplateMode.HTML); r2.setCharacterEncoding("UTF-8");
      te2.setTemplateResolver(r2); te2.setMessageResolver(te.getMessageResolvers().iterator().next());
      Context ctx=new Context(new Locale("de","DE"));
      ctx.setVariable("name","Bob"); ctx.setVariable("n",5); ctx.setVariable("flag",true); ctx.setVariable("empty","");
      ctx.setVariable("cls","c1 c2"); ctx.setVariable("url","https://e.x/?a=1&b='2'"); ctx.setVariable("markup","<i>x</i> & y");
      Files.write(Paths.get(out,"features.html"),te2.process("features",ctx).getBytes("UTF-8"));
    }
    for(Object[] c: cases){
      String[] l=((String)c[2]).split("_");
      Context ctx=new Context(new Locale(l[0],l[1]));
      Object[] kv=(Object[])c[3];
      for(int i=0;i<kv.length;i+=2) ctx.setVariable((String)kv[i],kv[i+1]);
      String s=te.process((String)c[0],ctx);
      Files.write(Paths.get(out,c[1]+".html"),s.getBytes("UTF-8"));
    }
  }
}

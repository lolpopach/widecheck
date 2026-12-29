fn main(){ while let Ok(s)=inquire::Text::new("Name:").prompt(){ println!("got: {s}"); } }
